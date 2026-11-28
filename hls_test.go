package byterange

import (
	"bytes"
	"strings"
	"testing"
)

func TestParsePlaylistRangesAndImplicitOffset(t *testing.T) {
	input := strings.Join([]string{
		"#EXTM3U",
		"#EXT-X-VERSION:7",
		`#EXT-X-MAP:URI="media.mp4",BYTERANGE="0x28@0x0"`,
		"#EXT-X-BYTERANGE:0x10@0x28",
		"media.mp4",
		"#EXT-X-BYTERANGE:48",
		"media.mp4",
		`#EXT-X-PART:DURATION=1.0,URI="media.mp4",BYTERANGE="0X10@0x58"`,
		"",
	}, "\r\n")
	p, err := ParsePlaylist([]byte(input))
	if err != nil {
		t.Fatalf("ParsePlaylist: %v", err)
	}
	if len(p.Ranges) != 4 {
		t.Fatalf("got %d ranges, want 4: %#v", len(p.Ranges), p.Ranges)
	}
	want := []ByteRange{
		{Offset: 0, Length: 40},
		{Offset: 40, Length: 16},
		{Offset: 56, Length: 48},
		{Offset: 88, Length: 16},
	}
	for i, r := range p.Ranges {
		if r.Range != want[i] {
			t.Errorf("range %d = %+v, want %+v", i, r.Range, want[i])
		}
	}
	if !p.Ranges[1].ExplicitOffset || p.Ranges[1].Kind != SegmentRange {
		t.Errorf("unexpected second entry: %#v", p.Ranges[1])
	}
	if p.Ranges[2].ExplicitOffset {
		t.Errorf("implicit offset should be recorded as implicit: %#v", p.Ranges[2])
	}
	if p.Ranges[3].Kind != PartRange {
		t.Errorf("part kind = %q", p.Ranges[3].Kind)
	}
}

func TestSetRangeChangesOnlyTargetValueAndPreservesNewlines(t *testing.T) {
	input := "#EXTM3U\r\n#EXT-X-MAP:URI=\"media.mp4\",BYTERANGE=\"0x10@0x0\"\r\n#EXT-X-BYTERANGE:0x20@0x10\r\nmedia.mp4\r\n"
	p, err := ParsePlaylist([]byte(input))
	if err != nil {
		t.Fatalf("ParsePlaylist: %v", err)
	}
	changed, err := p.SetRange(1, ByteRange{Offset: 16, Length: 64})
	if err != nil || !changed {
		t.Fatalf("SetRange changed=%v err=%v", changed, err)
	}
	got := string(p.Render())
	want := "#EXTM3U\r\n#EXT-X-MAP:URI=\"media.mp4\",BYTERANGE=\"0x10@0x0\"\r\n#EXT-X-BYTERANGE:64@16\r\nmedia.mp4\r\n"
	if got != want {
		t.Fatalf("rendered playlist:\n%q\nwant:\n%q", got, want)
	}
	if bytes.Count(p.Render(), []byte("\r\n")) != 4 {
		t.Fatal("CRLF line endings were not preserved")
	}
}

func TestParsePlaylistRejectsDanglingRange(t *testing.T) {
	_, err := ParsePlaylist([]byte("#EXTM3U\n#EXT-X-BYTERANGE:10@0\n#EXT-X-ENDLIST\n"))
	if err == nil {
		t.Fatal("expected dangling EXT-X-BYTERANGE error")
	}
}

func TestImplicitOffsetRequiresImmediatelyPrecedingRange(t *testing.T) {
	input := "#EXTM3U\n#EXT-X-BYTERANGE:10@0\nmedia.mp4\nmedia.mp4\n#EXT-X-BYTERANGE:10\nmedia.mp4\n"
	if _, err := ParsePlaylist([]byte(input)); err == nil {
		t.Fatal("expected implicit offset after an un-ranged segment to fail")
	}
}
