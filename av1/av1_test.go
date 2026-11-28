package av1

import (
	"os"
	"reflect"
	"testing"

	"av1grain/internal/bitio"
)

func loadFixture(t *testing.T) ([]byte, *Stream) {
	t.Helper()
	data, err := os.ReadFile("../testdata/grain.ivf")
	if err != nil {
		t.Fatal(err)
	}
	stream, err := ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	return data, stream
}

func TestParseFilmGrainBinding(t *testing.T) {
	_, stream := loadFixture(t)
	if !stream.Sequence.FilmGrainParamsPresent {
		t.Fatal("fixture should signal film grain")
	}
	if len(stream.Displays) != 10 {
		t.Fatalf("displays=%d, want 10", len(stream.Displays))
	}
	wantSeeds := []uint16{45231, 58755, 55374, 62136, 51993, 3362, 65517, 6743, 10124, 48612}
	for i, idx := range stream.Displays {
		frame := stream.Frames[idx]
		if frame.FilmGrain == nil || !frame.FilmGrain.Apply {
			t.Fatalf("display %d has no apply_grain", i)
		}
		if frame.GrainSourceFrame == nil {
			t.Fatalf("display %d grain is not bound", i)
		}
		if frame.FilmGrain.Seed != wantSeeds[i] {
			t.Fatalf("display %d seed=%d, want %d", i, frame.FilmGrain.Seed, wantSeeds[i])
		}
		if frame.ShowExistingFrame && !frame.GrainInherited {
			t.Fatalf("display %d show_existing_frame did not inherit grain", i)
		}
		source := findCodedFrame(stream, *frame.GrainSourceFrame)
		if source == nil {
			t.Fatalf("display %d source frame %d not found", i, *frame.GrainSourceFrame)
		}
		if !grainEqual(frame.FilmGrain, source.FilmGrain) {
			t.Fatalf("display %d effective grain differs from source frame %d", i, source.Index)
		}
	}
}

func TestCompareAndRepairStrippedGrain(t *testing.T) {
	_, source := loadFixture(t)
	strippedData := stripFilmGrain(t, source)
	stripped, err := ParseStream(strippedData)
	if err != nil {
		t.Fatal(err)
	}
	if stripped.Sequence.FilmGrainParamsPresent {
		t.Fatal("stripped stream still signals film grain")
	}
	for i, idx := range stripped.Displays {
		if stripped.Frames[idx].FilmGrain != nil {
			t.Fatalf("stripped display %d still has film grain", i)
		}
	}

	report := CompareStreams(source, stripped)
	if report.OK {
		t.Fatal("comparison should fail after grain removal")
	}
	if len(report.Grain.Lost) != len(source.Displays) {
		t.Fatalf("lost=%d, want %d", len(report.Grain.Lost), len(source.Displays))
	}
	if report.Payload.TilePayloadsChecked == 0 ||
		report.Payload.TilePayloadsChecked != report.Payload.TilePayloadsUnchanged {
		t.Fatalf("tile payload should be unchanged by header-only rewrite")
	}
	if report.Payload.MaxHeaderBitDelta <= 0 {
		t.Fatalf("expected a non-zero header bit delta")
	}

	repair, err := RepairFilmGrain(source, stripped)
	if err != nil {
		t.Fatal(err)
	}
	repaired, err := ParseStream(repair.Output)
	if err != nil {
		t.Fatal(err)
	}
	if !repair.Comparison.OK {
		t.Fatalf("repair verification failed: %+v", repair.Comparison.Diagnostics)
	}
	srcDisplays, outDisplays := source.DisplayedFrames(), repaired.DisplayedFrames()
	if len(srcDisplays) != len(outDisplays) {
		t.Fatalf("display count changed")
	}
	for i := range srcDisplays {
		if !grainEqual(srcDisplays[i].FilmGrain, outDisplays[i].FilmGrain) {
			t.Fatalf("display %d grain was not restored", i)
		}
	}
}

func TestCheckedInStrippedFixture(t *testing.T) {
	_, source := loadFixture(t)
	data, err := os.ReadFile("../testdata/grain-stripped.ivf")
	if err != nil {
		t.Fatal(err)
	}
	target, err := ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	report := CompareStreams(source, target)
	if report.OK || len(report.Grain.Lost) != 10 {
		t.Fatalf("unexpected fixture comparison: ok=%t lost=%d", report.OK, len(report.Grain.Lost))
	}
	if report.Payload.TilePayloadsUnchanged != report.Payload.TilePayloadsChecked {
		t.Fatalf("fixture must only remove header syntax")
	}
}

func TestMP4SampleExtractionAndComparison(t *testing.T) {
	_, source := loadFixture(t)
	mp4Data, err := os.ReadFile("../testdata/grain.mp4")
	if err != nil {
		t.Fatal(err)
	}
	mp4Stream, err := ParseStream(mp4Data)
	if err != nil {
		t.Fatal(err)
	}
	if mp4Stream.Format != "mp4" {
		t.Fatalf("format=%q, want mp4", mp4Stream.Format)
	}
	report := CompareStreams(source, mp4Stream)
	if !report.OK {
		t.Fatalf("IVF and MP4 payloads should compare equal: %+v", report.Diagnostics)
	}

	strippedData, err := os.ReadFile("../testdata/grain-stripped.mp4")
	if err != nil {
		t.Fatal(err)
	}
	stripped, err := ParseStream(strippedData)
	if err != nil {
		t.Fatal(err)
	}
	report = CompareStreams(source, stripped)
	if report.OK || len(report.Grain.Lost) != 10 {
		t.Fatalf("MP4 grain loss not detected: ok=%t lost=%d", report.OK, len(report.Grain.Lost))
	}
	if _, err := RepairFilmGrain(source, stripped); err == nil {
		t.Fatal("repair should reject MP4 container rewriting")
	}
}

func TestCompareDetectsMisboundGrain(t *testing.T) {
	_, source := loadFixture(t)
	misbound := shiftOneFrameGrain(t, source)
	report := CompareStreams(source, misbound)
	if report.OK {
		t.Fatal("comparison should fail for misbound grain")
	}
	if len(report.Grain.Mismatched) == 0 {
		t.Fatal("expected a grain parameter mismatch")
	}
	if report.Grain.Mismatched[0].LikelyBoundTo == "" {
		t.Fatal("expected a wrong-frame hint")
	}
}

func TestRepairRefusesChangedTile(t *testing.T) {
	_, source := loadFixture(t)
	var changedFrame *FrameHeader
	for _, frame := range source.Frames {
		if frame.OBU != nil && frame.OBU.Type == OBUFrame && frame.TileBytes > 1 {
			changedFrame = frame
			break
		}
	}
	if changedFrame == nil {
		t.Fatal("fixture has no tile payload")
	}
	var outFrames []IVFFrame
	for _, sample := range source.Samples {
		sampleData := append([]byte(nil), sample.Data...)
		if sample.Index == changedFrame.SampleIndex {
			offset := changedFrame.OBU.Offset + changedFrame.OBU.HeaderSize + changedFrame.HeaderBytes
			sampleData[offset] ^= 0x01
		}
		outFrames = append(outFrames, IVFFrame{Index: sample.Index, PTS: sample.PTS, Data: sampleData})
	}
	changed := BuildIVF(uint16(source.Sequence.MaxWidth), uint16(source.Sequence.MaxHeight), outFrames)
	target, err := ParseStream(changed)
	if err != nil {
		t.Fatal(err)
	}
	report := CompareStreams(source, target)
	if report.Payload.TilePayloadsUnchanged != report.Payload.TilePayloadsChecked-1 {
		t.Fatalf("expected exactly one changed tile payload")
	}
	if _, err := RepairFilmGrain(source, target); err == nil {
		t.Fatal("repair must reject changed tile payloads")
	}
}

func stripFilmGrain(t *testing.T, source *Stream) []byte {
	t.Helper()
	frames := make(map[int]*FrameHeader)
	for _, frame := range source.Frames {
		frames[frame.OBUIndex] = frame
	}
	obuIndex := 0
	var outFrames []IVFFrame
	for _, sample := range source.Samples {
		var sampleOut []byte
		for _, obu := range sample.OBUs {
			obuIndex++
			payload := obu.Payload
			switch obu.Type {
			case OBUSequenceHeader:
				patched := append([]byte(nil), payload...)
				if err := setBit(patched, source.Sequence.GrainFlagBit, false); err != nil {
					t.Fatal(err)
				}
				payload = patched
			case OBUFrameHeader, OBUFrame:
				frame := frames[obuIndex]
				if frame == nil || frame.ShowExistingFrame {
					break
				}
				prefixEnd := frame.GrainBitsStart
				if prefixEnd == 0 {
					prefixEnd = frame.HeaderBits
				}
				var w bitio.Writer
				w.AppendBits(frame.OBU.Payload, 0, prefixEnd)
				if obu.Type == OBUFrame {
					w.AlignToByte()
					w.AppendBytes(frame.OBU.Payload[frame.HeaderBytes:])
				} else {
					w.TrailingBits()
				}
				payload = w.Bytes()
			}
			sampleOut = appendOBU(sampleOut, obu, payload)
		}
		outFrames = append(outFrames, IVFFrame{Index: sample.Index, PTS: sample.PTS, Data: sampleOut})
	}
	return BuildIVF(uint16(source.Sequence.MaxWidth), uint16(source.Sequence.MaxHeight), outFrames)
}

func shiftOneFrameGrain(t *testing.T, source *Stream) *Stream {
	t.Helper()
	donor := findCodedFrame(source, 3)
	if donor == nil {
		t.Fatal("donor frame not found")
	}
	frames := make(map[int]*FrameHeader)
	for _, frame := range source.Frames {
		frames[frame.OBUIndex] = frame
	}
	obuIndex := 0
	var outFrames []IVFFrame
	for _, sample := range source.Samples {
		var sampleOut []byte
		for _, obu := range sample.OBUs {
			obuIndex++
			payload := obu.Payload
			if obu.Type == OBUFrameHeader || obu.Type == OBUFrame {
				frame := frames[obuIndex]
				if frame != nil && !frame.ShowExistingFrame && frame.Index == 4 {
					var w bitio.Writer
					w.AppendBits(frame.OBU.Payload, 0, frame.GrainBitsStart)
					w.AppendBits(donor.OBU.Payload, donor.GrainBitsStart, donor.GrainBitsEnd)
					if obu.Type == OBUFrame {
						w.AlignToByte()
						w.AppendBytes(frame.OBU.Payload[frame.HeaderBytes:])
					} else {
						w.TrailingBits()
					}
					payload = w.Bytes()
				}
			}
			sampleOut = appendOBU(sampleOut, obu, payload)
		}
		outFrames = append(outFrames, IVFFrame{Index: sample.Index, PTS: sample.PTS, Data: sampleOut})
	}
	data := BuildIVF(uint16(source.Sequence.MaxWidth), uint16(source.Sequence.MaxHeight), outFrames)
	stream, err := ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func findCodedFrame(stream *Stream, index int) *FrameHeader {
	for _, frame := range stream.Frames {
		if !frame.ShowExistingFrame && frame.Index == index {
			return frame
		}
	}
	return nil
}

func grainEqual(a, b *FilmGrain) bool {
	return reflect.DeepEqual(canonicalGrain(a), canonicalGrain(b))
}
