package bd

import "testing"

func TestParseCLPISegments(t *testing.T) {
	data := buildCLPI([]Segment{
		{ATCIndex: 0, STCID: 0, SPNStart: 10, PresentationStart: 45000, PresentationEnd: 900000},
		{ATCIndex: 0, STCID: 1, SPNStart: 500, PresentationStart: 900000, PresentationEnd: 1_800_000},
	})
	clip, err := ParseCLPI(data)
	if err != nil {
		t.Fatal(err)
	}
	if clip.SourcePackets != 1000 || len(clip.Segments) != 2 {
		t.Fatalf("unexpected clip: %+v", clip)
	}
	segment, ok := clip.SegmentForSTC(1)
	if !ok || segment.PresentationStart != 900000 || segment.SPNStart != 500 {
		t.Fatalf("unexpected segment: %+v", segment)
	}
	if _, ok := clip.SegmentForSTC(9); ok {
		t.Fatal("found nonexistent STC")
	}
}

func TestParseCLPIRejectsBadMagic(t *testing.T) {
	data := buildCLPI(nil)
	data[0] = 'X'
	if _, err := ParseCLPI(data); err == nil {
		t.Fatal("expected bad magic error")
	}
}
