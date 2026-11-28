package vp9superframe

import (
	"bytes"
	"errors"
	"testing"
)

func frameWithHeader(header byte, size int) []byte {
	if size < 1 {
		panic("frame size must be positive")
	}
	frame := make([]byte, size)
	frame[0] = header
	for i := 1; i < size; i++ {
		frame[i] = byte(i)
	}
	return frame
}

func indexFor(sizes []uint32) []byte {
	width := 1
	var max uint32
	for _, size := range sizes {
		if size > max {
			max = size
		}
	}
	for width < maxSizeLen && uint64(max) > maxUint(width) {
		width++
	}
	marker := byte(markerBits | ((width - 1) << 3) | (len(sizes) - 1))
	index := []byte{marker}
	for _, size := range sizes {
		for j := 0; j < width; j++ {
			index = append(index, byte(size>>(8*j)))
		}
	}
	return append(index, marker)
}

func TestParseFrameHeader(t *testing.T) {
	tests := []struct {
		name     string
		first    byte
		profile  int
		existing bool
		key      bool
		show     bool
		err      bool
		visible  bool
	}{
		{name: "profile0 hidden key", first: 0x80, profile: 0, key: true},
		{name: "profile0 visible key", first: 0x82, profile: 0, key: true, show: true, visible: true},
		{name: "profile2 hidden inter", first: 0x94, profile: 2},
		{name: "profile3 visible inter", first: 0xb6, profile: 3, show: true, visible: true},
		{name: "show existing", first: 0x88, existing: true, visible: true},
		{name: "bad marker", first: 0x40, err: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header, err := ParseFrameHeader([]byte{tt.first})
			if tt.err {
				if !errors.Is(err, ErrInvalidFrameHeader) {
					t.Fatalf("error = %v, want ErrInvalidFrameHeader", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if header.Profile != tt.profile {
				t.Errorf("Profile = %d, want %d", header.Profile, tt.profile)
			}
			if header.ShowExistingFrame != tt.existing {
				t.Errorf("ShowExistingFrame = %v, want %v", header.ShowExistingFrame, tt.existing)
			}
			if header.KeyFrame != tt.key {
				t.Errorf("KeyFrame = %v, want %v", header.KeyFrame, tt.key)
			}
			if header.ShowFrame != tt.show {
				t.Errorf("ShowFrame = %v, want %v", header.ShowFrame, tt.show)
			}
			if header.Visible != tt.visible {
				t.Errorf("Visible = %v, want %v", header.Visible, tt.visible)
			}
		})
	}
}

func TestEncodeParseRoundTrip(t *testing.T) {
	frames := [][]byte{
		frameWithHeader(0x80, 5),
		frameWithHeader(0x96, 260),
		frameWithHeader(0x8a, 7),
	}
	payload, err := Encode(frames)
	if err != nil {
		t.Fatal(err)
	}

	sf, err := Parse(payload)
	if err != nil {
		t.Fatal(err)
	}
	if sf.Index.Frames != len(frames) || sf.Index.SizeBytes != 2 {
		t.Fatalf("index = frames %d, size bytes %d", sf.Index.Frames, sf.Index.SizeBytes)
	}
	if sf.Index.Offset != 5+260+7 || sf.PayloadEnd != sf.Index.Offset {
		t.Fatalf("offset = %d, payload end = %d", sf.Index.Offset, sf.PayloadEnd)
	}
	if len(sf.Frames) != len(frames) {
		t.Fatalf("frames = %d, want %d", len(sf.Frames), len(frames))
	}
	for i, frame := range sf.Frames {
		if frame.Offset != []int{0, 5, 265}[i] {
			t.Errorf("frame %d offset = %d", i, frame.Offset)
		}
		if !bytes.Equal(frame.Data, frames[i]) {
			t.Errorf("frame %d data changed", i)
		}
	}
	if !sf.Frames[0].Header.KeyFrame || sf.Frames[0].Header.Visible {
		t.Error("first frame header semantics changed")
	}
	if sf.Frames[2].Header.ShowExistingFrame != true || !sf.Frames[2].Header.Visible {
		t.Error("show_existing_frame semantics lost")
	}
}

func TestIndexIsLittleEndian(t *testing.T) {
	first := frameWithHeader(0x80, 3)
	second := frameWithHeader(0x82, 4)
	sizes := []uint32{3, 4}
	payload := append(append(append([]byte(nil), first...), second...), indexFor(sizes)...)

	sf, err := Parse(payload)
	if err != nil {
		t.Fatal(err)
	}
	if sf.Index.FrameSizes[0] != 3 || sf.Index.FrameSizes[1] != 4 {
		t.Fatalf("sizes = %v", sf.Index.FrameSizes)
	}
	if got := payload[len(payload)-2-len(sizes)]; got != 0xc1 {
		t.Fatalf("marker = %#x, want 0xc1", got)
	}
}

func TestEncodeChoosesWidthFromLongestFrame(t *testing.T) {
	frames := [][]byte{
		frameWithHeader(0x80, 200),
		frameWithHeader(0x82, 200),
	}
	payload, err := Encode(frames)
	if err != nil {
		t.Fatal(err)
	}
	sf, err := Parse(payload)
	if err != nil {
		t.Fatal(err)
	}
	if sf.Index.SizeBytes != 1 {
		t.Fatalf("SizeBytes = %d, want 1", sf.Index.SizeBytes)
	}
}
