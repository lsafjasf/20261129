package av1

import (
	"bytes"
	"fmt"

	"av1grain/internal/bitio"
)

type RepairResult struct {
	Output       []byte         `json:"-"`
	Frames       int            `json:"frames_rebuilt"`
	SequenceOBUs int            `json:"sequence_headers_rebuilt"`
	Comparison   *CompareReport `json:"verification"`
}

// RepairFilmGrain restores source film grain syntax into a target remux. It is
// deliberately metadata-only: every target tile payload must be byte-identical
// to the source before any output is produced.
func RepairFilmGrain(source, target *Stream) (*RepairResult, error) {
	if source.Sequence == nil || target.Sequence == nil {
		return nil, fmt.Errorf("missing sequence header")
	}
	if target.Format != "ivf" && target.Format != "obu" {
		return nil, fmt.Errorf("repair writes IVF/raw OBU; %s container rewriting is not supported", target.Format)
	}
	if !source.Sequence.FilmGrainParamsPresent {
		return nil, fmt.Errorf("source sequence header does not signal film grain")
	}
	if err := ensureSequenceCompatible(source, target); err != nil {
		return nil, err
	}
	if err := ensureFrameHeadersCompatible(source, target); err != nil {
		return nil, err
	}
	if err := ensureTilePayloadsEqual(source, target); err != nil {
		return nil, err
	}

	sourceByIndex := make(map[int]*FrameHeader)
	for _, frame := range source.Frames {
		if !frame.ShowExistingFrame {
			sourceByIndex[frame.Index] = frame
		}
	}
	targetByOBU := make(map[int]*FrameHeader)
	for _, frame := range target.Frames {
		targetByOBU[frame.OBUIndex] = frame
	}

	result := &RepairResult{}
	obuIndex := 0
	var outputFrames []IVFFrame
	for _, sample := range target.Samples {
		var sampleOut []byte
		for _, obu := range sample.OBUs {
			obuIndex++
			payload := obu.Payload
			switch obu.Type {
			case OBUSequenceHeader:
				patched := append([]byte(nil), payload...)
				if err := setBit(patched, target.Sequence.GrainFlagBit, true); err != nil {
					return nil, err
				}
				payload = patched
				result.SequenceOBUs++
			case OBUFrameHeader, OBUFrame:
				frame := targetByOBU[obuIndex]
				if frame == nil {
					return nil, fmt.Errorf("target OBU %d has no parsed frame header", obuIndex)
				}
				if frame.ShowExistingFrame {
					break
				}
				srcFrame := sourceByIndex[frame.Index]
				if srcFrame == nil {
					return nil, fmt.Errorf("source has no coded frame %d", frame.Index)
				}
				rebuilt, err := rebuildFramePayload(srcFrame, frame)
				if err != nil {
					return nil, fmt.Errorf("frame %d: %w", frame.Index, err)
				}
				payload = rebuilt
				result.Frames++
			}
			sampleOut = appendOBU(sampleOut, obu, payload)
		}
		outputFrames = append(outputFrames, IVFFrame{Index: sample.Index, PTS: sample.PTS, Data: sampleOut})
	}

	var output []byte
	if target.Format == "ivf" {
		output = BuildIVFFromHeader(target.IVFHeader, outputFrames)
	} else {
		for _, sample := range outputFrames {
			output = append(output, sample.Data...)
		}
	}
	repaired, err := ParseStream(output)
	if err != nil {
		return nil, fmt.Errorf("repaired bitstream does not parse: %w", err)
	}
	report := CompareStreams(source, repaired)
	if !report.OK {
		return nil, fmt.Errorf("repair verification failed: %s", firstDiagnostic(report))
	}
	if report.Payload.TilePayloadsChecked == 0 ||
		report.Payload.TilePayloadsUnchanged != report.Payload.TilePayloadsChecked {
		return nil, fmt.Errorf("repair verification did not preserve every tile payload")
	}
	result.Output = output
	result.Comparison = report
	return result, nil
}

func ensureSequenceCompatible(source, target *Stream) error {
	src, tgt := source.Sequence, target.Sequence
	if src.GrainFlagBit != tgt.GrainFlagBit {
		return fmt.Errorf("sequence headers place film_grain_params_present at different bit offsets")
	}
	srcOBU := firstOBU(source, OBUSequenceHeader)
	tgtOBU := firstOBU(target, OBUSequenceHeader)
	if srcOBU == nil || tgtOBU == nil {
		return fmt.Errorf("missing sequence header OBU")
	}
	if len(srcOBU.Payload) != len(tgtOBU.Payload) {
		return fmt.Errorf("sequence header sizes differ; refusing a non-metadata rewrite")
	}
	for i := range srcOBU.Payload {
		if i*8 <= src.GrainFlagBit && src.GrainFlagBit < (i+1)*8 {
			mask := byte(1 << (7 - uint(src.GrainFlagBit&7)))
			if srcOBU.Payload[i]&^mask != tgtOBU.Payload[i]&^mask {
				return fmt.Errorf("sequence header differs outside film_grain_params_present")
			}
			continue
		}
		if srcOBU.Payload[i] != tgtOBU.Payload[i] {
			return fmt.Errorf("sequence header differs outside film_grain_params_present")
		}
	}
	return nil
}

func ensureFrameHeadersCompatible(source, target *Stream) error {
	srcFrames := codedOBUFrames(source)
	tgtFrames := codedOBUFrames(target)
	if len(srcFrames) != len(tgtFrames) {
		return fmt.Errorf("coded frame count differs: source=%d target=%d", len(srcFrames), len(tgtFrames))
	}
	for i := range srcFrames {
		src, tgt := srcFrames[i], tgtFrames[i]
		if src.FrameType != tgt.FrameType || src.ShowFrame != tgt.ShowFrame ||
			src.ShowableFrame != tgt.ShowableFrame {
			return fmt.Errorf("frame %d presentation differs; refusing to bind grain to a different frame", i)
		}
		if src.RefIdx != tgt.RefIdx {
			return fmt.Errorf("frame %d reference layout differs; update_grain references would not be stable", i)
		}
		if src.OBU.Type != tgt.OBU.Type {
			return fmt.Errorf("frame %d OBU type differs", i)
		}
	}
	return nil
}

func ensureTilePayloadsEqual(source, target *Stream) error {
	srcFrames := codedOBUFrames(source)
	tgtFrames := codedOBUFrames(target)
	for i := range srcFrames {
		src, tgt := srcFrames[i], tgtFrames[i]
		if src.OBU.Type != OBUFrame {
			continue
		}
		srcTile := src.OBU.Payload[src.HeaderBytes:]
		tgtTile := tgt.OBU.Payload[tgt.HeaderBytes:]
		if !bytes.Equal(srcTile, tgtTile) {
			return fmt.Errorf("frame %d tile payload differs; re-encoding is outside this repair", src.Index)
		}
	}
	srcTiles := tileOBUPayloads(source)
	tgtTiles := tileOBUPayloads(target)
	if len(srcTiles) != len(tgtTiles) {
		return fmt.Errorf("tile group/list OBU count differs")
	}
	for i := range srcTiles {
		if !bytes.Equal(srcTiles[i], tgtTiles[i]) {
			return fmt.Errorf("tile group/list OBU %d payload differs", i)
		}
	}
	return nil
}

func rebuildFramePayload(source, target *FrameHeader) ([]byte, error) {
	if source.OBU == nil || target.OBU == nil {
		return nil, fmt.Errorf("missing OBU")
	}
	prefixEnd := target.GrainBitsStart
	if !target.GrainSignaled {
		prefixEnd = target.HeaderBits
	}
	if prefixEnd < 0 || prefixEnd > len(target.OBU.Payload)*8 {
		return nil, fmt.Errorf("invalid target header bit position %d", prefixEnd)
	}
	var w bitio.Writer
	w.AppendBits(target.OBU.Payload, 0, prefixEnd)
	if source.GrainSignaled {
		if source.GrainBitsStart < 0 || source.GrainBitsEnd < source.GrainBitsStart ||
			source.GrainBitsEnd > len(source.OBU.Payload)*8 {
			return nil, fmt.Errorf("invalid source film grain bit range")
		}
		w.AppendBits(source.OBU.Payload, source.GrainBitsStart, source.GrainBitsEnd)
	}
	if target.OBU.Type == OBUFrame {
		w.AlignToByte()
		if target.HeaderBytes > len(target.OBU.Payload) {
			return nil, fmt.Errorf("invalid target tile offset")
		}
		w.AppendBytes(target.OBU.Payload[target.HeaderBytes:])
	} else {
		w.TrailingBits()
	}
	return w.Bytes(), nil
}

func appendOBU(dst []byte, obu OBU, payload []byte) []byte {
	rawHeader := append([]byte(nil), obu.Header[:obu.RawHeaderLen]...)
	rawHeader[0] |= 0x02
	dst = append(dst, rawHeader...)
	dst = appendLEB128(dst, uint64(len(payload)))
	dst = append(dst, payload...)
	return dst
}

func appendLEB128(dst []byte, value uint64) []byte {
	for {
		b := byte(value & 0x7f)
		value >>= 7
		if value != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if value == 0 {
			return dst
		}
	}
}

func setBit(data []byte, pos int, value bool) error {
	if pos < 0 || pos >= len(data)*8 {
		return fmt.Errorf("bit position %d outside buffer", pos)
	}
	mask := byte(1 << (7 - uint(pos&7)))
	if value {
		data[pos>>3] |= mask
	} else {
		data[pos>>3] &^= mask
	}
	return nil
}

func tileOBUPayloads(stream *Stream) [][]byte {
	var payloads [][]byte
	for _, sample := range stream.Samples {
		for _, obu := range sample.OBUs {
			if obu.Type == OBUTileGroup || obu.Type == OBUTileList {
				payloads = append(payloads, obu.Payload)
			}
		}
	}
	return payloads
}

func firstOBU(stream *Stream, typ OBUType) *OBU {
	for i := range stream.Samples {
		for j := range stream.Samples[i].OBUs {
			if stream.Samples[i].OBUs[j].Type == typ {
				return &stream.Samples[i].OBUs[j]
			}
		}
	}
	return nil
}

func firstDiagnostic(report *CompareReport) string {
	if len(report.Diagnostics) == 0 {
		return "no comparison diagnostics"
	}
	return report.Diagnostics[0].Code + ": " + report.Diagnostics[0].Message
}
