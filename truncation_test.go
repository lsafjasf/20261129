package vp9superframe

import (
	"bytes"
	"errors"
	"testing"
)

func TestTruncatedThirdFrameKeepsLastCompleteFrame(t *testing.T) {
	first := frameWithHeader(0x80, 7)
	second := frameWithHeader(0x82, 9)
	declared := []uint32{uint32(len(first)), uint32(len(second)), 11}

	payload := append(append(append([]byte(nil), first...), second...), indexFor(declared)...)
	sf, err := Parse(payload)
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", err)
	}
	if !sf.Truncated {
		t.Fatal("Truncated = false")
	}
	if sf.Truncation.FrameIndex != 2 {
		t.Errorf("FrameIndex = %d, want 2", sf.Truncation.FrameIndex)
	}
	if sf.Truncation.Offset != len(first)+len(second) {
		t.Errorf("Offset = %d, want %d", sf.Truncation.Offset, len(first)+len(second))
	}
	if sf.Truncation.Available != 0 || sf.Truncation.Missing != 11 {
		t.Errorf("available = %d, missing = %d", sf.Truncation.Available, sf.Truncation.Missing)
	}
	if len(sf.Frames) != 2 {
		t.Fatalf("complete frames = %d, want 2", len(sf.Frames))
	}
	if !bytes.Equal(sf.Frames[0].Data, first) || !bytes.Equal(sf.Frames[1].Data, second) {
		t.Fatal("retained frame bytes changed")
	}

	last, ok := sf.LastFrame()
	if !ok || !last.Header.Visible {
		t.Fatal("last complete frame lost its visible semantics")
	}
	if !bytes.Equal(last.Data, second) {
		t.Fatal("LastFrame is not the second frame")
	}

	rebuilt, err := Repack(sf)
	if err != nil {
		t.Fatal(err)
	}
	reparsed, err := Parse(rebuilt)
	if err != nil {
		t.Fatal(err)
	}
	if len(reparsed.Frames) != 2 {
		t.Fatalf("repacked frames = %d, want 2", len(reparsed.Frames))
	}
	if !reparsed.Frames[1].Header.Visible {
		t.Fatal("repack changed the final show_frame bit")
	}
	if !bytes.Equal(reparsed.Frames[1].Data, second) {
		t.Fatal("repack changed the final frame")
	}
}

func TestSurplusPayloadIsNeverSplicedIntoFrames(t *testing.T) {
	first := frameWithHeader(0x80, 5)
	second := frameWithHeader(0x82, 6)
	nextPacket := frameWithHeader(0x96, 13)
	sizes := []uint32{uint32(len(first)), uint32(len(second))}

	var payload []byte
	payload = append(payload, first...)
	payload = append(payload, second...)
	payload = append(payload, nextPacket...)
	payload = append(payload, indexFor(sizes)...)

	sf, err := Parse(payload)
	if !errors.Is(err, ErrUnexpectedPayload) {
		t.Fatalf("error = %v, want ErrUnexpectedPayload", err)
	}
	if sf.SurplusBytes != len(nextPacket) || sf.SurplusOffset != len(first)+len(second) {
		t.Fatalf("surplus = %d at %d", sf.SurplusBytes, sf.SurplusOffset)
	}
	if len(sf.Frames) != 2 {
		t.Fatalf("frames = %d, want 2", len(sf.Frames))
	}
	if bytes.Contains(sf.Frames[1].Data, nextPacket) {
		t.Fatal("next packet was included in the last frame")
	}

	rebuilt, err := Repack(sf)
	if err != nil {
		t.Fatal(err)
	}
	reparsed, err := Parse(rebuilt)
	if err != nil {
		t.Fatal(err)
	}
	if len(reparsed.Frames) != 2 {
		t.Fatalf("repacked frames = %d, want 2", len(reparsed.Frames))
	}
	if reparsed.Index.Offset != len(first)+len(second) {
		t.Fatalf("repacked payload contains surplus: end = %d", reparsed.Index.Offset)
	}
}

func TestTruncationBeforeFirstCompleteFrame(t *testing.T) {
	payload := indexFor([]uint32{10, 10, 10})
	sf, err := Parse(payload)
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", err)
	}
	if len(sf.Frames) != 0 || sf.Truncation.FrameIndex != 0 {
		t.Fatalf("frames = %d, frame index = %d", len(sf.Frames), sf.Truncation.FrameIndex)
	}
	if _, err := Repack(sf); !errors.Is(err, ErrNoCompleteFrames) {
		t.Fatalf("Repack error = %v, want ErrNoCompleteFrames", err)
	}
}

func TestLastVisibleFrameSurvivesHiddenTail(t *testing.T) {
	first := frameWithHeader(0x82, 6)
	second := frameWithHeader(0x80, 7)
	sizes := []uint32{uint32(len(first)), uint32(len(second)), 20}
	payload := append(append(append([]byte(nil), first...), second...), indexFor(sizes)...)

	sf, err := Parse(payload)
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", err)
	}
	last, _ := sf.LastFrame()
	if last.Header.Visible {
		t.Fatal("hidden tail frame was made visible")
	}
	visible, ok := sf.LastVisibleFrame()
	if !ok || visible.Offset != 0 || !visible.Header.ShowFrame {
		t.Fatal("last visible frame semantics were lost")
	}
}

func TestIndexValidation(t *testing.T) {
	frame := frameWithHeader(0x82, 3)
	tests := []struct {
		name    string
		payload []byte
		want    error
	}{
		{name: "empty", want: ErrNoSuperframeIndex},
		{name: "no marker", payload: frame, want: ErrNoSuperframeIndex},
		{name: "short index", payload: []byte{0xc0}, want: ErrInvalidSuperframeIndex},
		{name: "leading marker mismatch",
			payload: append(append([]byte(nil), frame...), 0xc0, 0x03, 0xc1),
			want:    ErrInvalidSuperframeIndex},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.payload)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}
