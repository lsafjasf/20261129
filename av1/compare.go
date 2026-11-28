package av1

import (
	"bytes"
	"fmt"
	"reflect"
)

type StreamSummary struct {
	Format       string `json:"format"`
	Bytes        int    `json:"bytes"`
	Frames       int    `json:"frames"`
	Displays     int    `json:"displays"`
	GrainEnabled bool   `json:"film_grain_params_present"`
}

type GrainLoss struct {
	Display       int    `json:"display"`
	SourceFrame   int    `json:"source_frame"`
	TargetFrame   int    `json:"target_frame"`
	SourceSeed    uint16 `json:"source_seed"`
	TargetApplied bool   `json:"target_apply_grain"`
}

type GrainMismatch struct {
	Display              int    `json:"display"`
	SourceFrame          int    `json:"source_frame"`
	TargetFrame          int    `json:"target_frame"`
	SourceSeed           uint16 `json:"source_seed"`
	TargetSeed           uint16 `json:"target_seed"`
	LikelyBoundTo        string `json:"likely_bound_to,omitempty"`
	MatchedSourceDisplay *int   `json:"matched_source_display,omitempty"`
	MatchedSourceFrame   *int   `json:"matched_source_frame,omitempty"`
}

type GrainBinding struct {
	Display            int    `json:"display"`
	Frame              int    `json:"frame"`
	Update             bool   `json:"update_grain"`
	FilmGrainParamsRef *uint8 `json:"film_grain_params_ref_idx,omitempty"`
	GrainSourceFrame   *int   `json:"grain_source_frame,omitempty"`
}

type GrainCheck struct {
	DisplayFrames   int             `json:"display_frames"`
	SourceWithGrain int             `json:"source_frames_with_grain"`
	TargetWithGrain int             `json:"target_frames_with_grain"`
	Lost            []GrainLoss     `json:"lost,omitempty"`
	Mismatched      []GrainMismatch `json:"mismatched,omitempty"`
	Bindings        []GrainBinding  `json:"bindings,omitempty"`
	BindingValid    bool            `json:"binding_valid"`
}

type PayloadCheck struct {
	FrameIndex              int    `json:"frame_index"`
	OBUType                 string `json:"obu_type"`
	SourceHeaderBits        int    `json:"source_header_bits"`
	TargetHeaderBits        int    `json:"target_header_bits"`
	HeaderBitDelta          int    `json:"header_bit_delta"`
	SourceGrainBits         int    `json:"source_film_grain_bits,omitempty"`
	TargetGrainBits         int    `json:"target_film_grain_bits,omitempty"`
	SourcePayloadBytes      int    `json:"source_obu_payload_bytes"`
	TargetPayloadBytes      int    `json:"target_obu_payload_bytes"`
	SourceTileBytes         int    `json:"source_tile_bytes"`
	TargetTileBytes         int    `json:"target_tile_bytes"`
	TileChecked             bool   `json:"tile_checked"`
	TileUnchanged           bool   `json:"tile_unchanged"`
	FirstChangedTileByte    *int   `json:"first_changed_tile_byte,omitempty"`
	LastChangedTileByte     *int   `json:"last_changed_tile_byte,omitempty"`
	FirstChangedPayloadByte *int   `json:"first_changed_payload_byte,omitempty"`
	LastChangedPayloadByte  *int   `json:"last_changed_payload_byte,omitempty"`
}

type PayloadSummary struct {
	FramesCompared         int            `json:"frames_compared"`
	TilePayloadsChecked    int            `json:"tile_payloads_checked"`
	TilePayloadsUnchanged  int            `json:"tile_payloads_unchanged"`
	MaxHeaderBitDelta      int            `json:"max_header_bit_delta"`
	MaxOBUPayloadByteDelta int            `json:"max_obu_payload_byte_delta"`
	MaxSampleByteDelta     int            `json:"max_sample_byte_delta"`
	Frames                 []PayloadCheck `json:"frames,omitempty"`
}

type CompareReport struct {
	OK          bool           `json:"ok"`
	Source      StreamSummary  `json:"source"`
	Target      StreamSummary  `json:"target"`
	Grain       GrainCheck     `json:"grain"`
	Payload     PayloadSummary `json:"payload"`
	Diagnostics []Diagnostic   `json:"diagnostics,omitempty"`
}

func CompareStreams(source, target *Stream) *CompareReport {
	report := &CompareReport{
		Source: summarize(source),
		Target: summarize(target),
	}
	report.compareGrain(source, target)
	report.comparePayload(source, target)
	if len(source.Displays) != len(target.Displays) {
		report.add("error", "display_count_mismatch",
			fmt.Sprintf("source has %d displayed frames, target has %d", len(source.Displays), len(target.Displays)))
	}
	if source.Sequence.FilmGrainParamsPresent && !target.Sequence.FilmGrainParamsPresent {
		report.add("error", "sequence_grain_disabled",
			"target sequence_header.film_grain_params_present=0; this disables film grain syntax rather than preserving it")
	}
	if len(report.Grain.Lost) > 0 {
		report.add("error", "grain_disappeared",
			fmt.Sprintf("%d displayed frames lost apply_grain; decoded banding is expected because synthesis metadata is absent",
				len(report.Grain.Lost)))
	}
	if len(report.Grain.Mismatched) > 0 {
		report.add("error", "grain_params_mismatch",
			fmt.Sprintf("%d displayed frames have different effective film grain parameters", len(report.Grain.Mismatched)))
	}
	report.OK = len(report.Diagnostics) == 0
	return report
}

func summarize(stream *Stream) StreamSummary {
	return StreamSummary{
		Format:       stream.Format,
		Bytes:        stream.ByteLength,
		Frames:       len(stream.Frames),
		Displays:     len(stream.Displays),
		GrainEnabled: stream.Sequence != nil && stream.Sequence.FilmGrainParamsPresent,
	}
}

func (r *CompareReport) add(severity, code, message string) {
	r.Diagnostics = append(r.Diagnostics, Diagnostic{Severity: severity, Code: code, Message: message})
}

func (r *CompareReport) compareGrain(source, target *Stream) {
	srcDisplays := source.DisplayedFrames()
	tgtDisplays := target.DisplayedFrames()
	count := min(len(srcDisplays), len(tgtDisplays))
	check := GrainCheck{DisplayFrames: count, BindingValid: true}
	srcFingerprints := make([]*FilmGrain, len(srcDisplays))
	for i, frame := range srcDisplays {
		if frame.FilmGrain != nil && frame.FilmGrain.Apply {
			check.SourceWithGrain++
		}
		srcFingerprints[i] = canonicalGrain(frame.FilmGrain)
	}
	for i := 0; i < count; i++ {
		srcFrame, tgtFrame := srcDisplays[i], tgtDisplays[i]
		srcGrain := activeGrain(srcFrame)
		tgtGrain := activeGrain(tgtFrame)
		if tgtGrain != nil {
			check.TargetWithGrain++
			check.Bindings = append(check.Bindings, GrainBinding{
				Display: i, Frame: tgtFrame.Index, Update: tgtGrain.Update,
				FilmGrainParamsRef: tgtGrain.RefIdx, GrainSourceFrame: tgtFrame.GrainSourceFrame,
			})
			if tgtFrame.GrainSourceFrame == nil {
				check.BindingValid = false
			}
		}
		if srcGrain == nil {
			continue
		}
		if tgtGrain == nil {
			check.Lost = append(check.Lost, GrainLoss{
				Display: i, SourceFrame: srcFrame.Index, TargetFrame: tgtFrame.Index,
				SourceSeed: srcGrain.Seed,
			})
			continue
		}
		srcCanonical := canonicalGrain(srcGrain)
		if reflect.DeepEqual(srcCanonical, canonicalGrain(tgtGrain)) {
			continue
		}
		mismatch := GrainMismatch{
			Display: i, SourceFrame: srcFrame.Index, TargetFrame: tgtFrame.Index,
			SourceSeed: srcGrain.Seed, TargetSeed: tgtGrain.Seed,
		}
		nearest := -1
		for j := range srcFingerprints {
			if j == i || srcFingerprints[j] == nil {
				continue
			}
			if reflect.DeepEqual(srcFingerprints[j], canonicalGrain(tgtGrain)) {
				if nearest < 0 || abs(j-i) < abs(nearest-i) {
					nearest = j
				}
			}
		}
		if nearest >= 0 {
			mismatch.MatchedSourceDisplay = intPtr(nearest)
			mismatch.MatchedSourceFrame = intPtr(srcDisplays[nearest].Index)
			switch {
			case nearest == i-1:
				mismatch.LikelyBoundTo = "previous_source_frame"
			case nearest == i+1:
				mismatch.LikelyBoundTo = "next_source_frame"
			default:
				mismatch.LikelyBoundTo = "another_source_frame"
			}
		}
		check.Mismatched = append(check.Mismatched, mismatch)
	}
	r.Grain = check
	if !check.BindingValid {
		r.add("error", "grain_binding_invalid", "an apply_grain frame has no bound coded source frame")
	}
}

func activeGrain(frame *FrameHeader) *FilmGrain {
	if frame == nil || frame.FilmGrain == nil || !frame.FilmGrain.Apply {
		return nil
	}
	return frame.FilmGrain
}

func canonicalGrain(grain *FilmGrain) *FilmGrain {
	if grain == nil || !grain.Apply {
		return nil
	}
	out := grain.clone()
	out.Update = false
	out.RefIdx = nil
	return out
}

func (r *CompareReport) comparePayload(source, target *Stream) {
	srcFrames := codedOBUFrames(source)
	tgtFrames := codedOBUFrames(target)
	count := min(len(srcFrames), len(tgtFrames))
	payload := PayloadSummary{FramesCompared: count}
	for i := 0; i < count; i++ {
		src, tgt := srcFrames[i], tgtFrames[i]
		if src.OBU == nil || tgt.OBU == nil {
			continue
		}
		check := PayloadCheck{
			FrameIndex:         src.Index,
			OBUType:            src.OBU.Type.String(),
			SourceHeaderBits:   src.HeaderBits,
			TargetHeaderBits:   tgt.HeaderBits,
			HeaderBitDelta:     tgt.HeaderBits - src.HeaderBits,
			SourceGrainBits:    grainBitLength(src),
			TargetGrainBits:    grainBitLength(tgt),
			SourcePayloadBytes: len(src.OBU.Payload),
			TargetPayloadBytes: len(tgt.OBU.Payload),
		}
		payload.MaxHeaderBitDelta = max(payload.MaxHeaderBitDelta, abs(check.HeaderBitDelta))
		payload.MaxOBUPayloadByteDelta = max(payload.MaxOBUPayloadByteDelta,
			abs(len(src.OBU.Payload)-len(tgt.OBU.Payload)))
		if src.SampleIndex < len(source.Samples) && tgt.SampleIndex < len(target.Samples) {
			payload.MaxSampleByteDelta = max(payload.MaxSampleByteDelta,
				abs(len(source.Samples[src.SampleIndex].Data)-len(target.Samples[tgt.SampleIndex].Data)))
		}
		if src.OBU.Type == OBUFrame && tgt.OBU.Type == OBUFrame {
			srcTile := src.OBU.Payload[src.HeaderBytes:]
			tgtTile := tgt.OBU.Payload[tgt.HeaderBytes:]
			check.TileChecked = true
			check.SourceTileBytes = len(srcTile)
			check.TargetTileBytes = len(tgtTile)
			check.TileUnchanged = bytes.Equal(srcTile, tgtTile)
			payload.TilePayloadsChecked++
			if check.TileUnchanged {
				payload.TilePayloadsUnchanged++
			} else {
				first, last := diffRange(srcTile, tgtTile)
				check.FirstChangedTileByte, check.LastChangedTileByte = first, last
				r.add("error", "tile_payload_changed",
					fmt.Sprintf("frame %d tile payload changed (source %d bytes, target %d bytes)",
						i, len(srcTile), len(tgtTile)))
			}
		}
		if len(src.OBU.Payload) == len(tgt.OBU.Payload) {
			first, last := diffRange(src.OBU.Payload, tgt.OBU.Payload)
			check.FirstChangedPayloadByte, check.LastChangedPayloadByte = first, last
		}
		payload.Frames = append(payload.Frames, check)
	}
	if len(srcFrames) != len(tgtFrames) {
		r.add("error", "coded_frame_count_mismatch",
			fmt.Sprintf("source has %d coded frame OBUs, target has %d", len(srcFrames), len(tgtFrames)))
	}
	if payload.TilePayloadsChecked > 0 && payload.TilePayloadsChecked != payload.TilePayloadsUnchanged {
		r.add("warning", "payload_not_byte_preserving",
			"at least one tile payload changed; this is not a metadata-only AV1 rewrite")
	}
	r.Payload = payload
}

func codedOBUFrames(stream *Stream) []*FrameHeader {
	var frames []*FrameHeader
	for _, frame := range stream.Frames {
		if frame.ShowExistingFrame || frame.OBU == nil {
			continue
		}
		frames = append(frames, frame)
	}
	return frames
}

func grainBitLength(frame *FrameHeader) int {
	if !frame.GrainSignaled {
		return 0
	}
	return frame.GrainBitsEnd - frame.GrainBitsStart
}

func diffRange(a, b []byte) (*int, *int) {
	first, last := -1, -1
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if len(a) != len(b) {
		if first < 0 {
			first = n
		}
		last = max(len(a), len(b)) - 1
	}
	if first < 0 {
		return nil, nil
	}
	return intPtr(first), intPtr(last)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
