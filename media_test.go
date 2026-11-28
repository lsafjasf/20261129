package byterange

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func makeBox(typ string, payload int) []byte {
	if len(typ) != 4 {
		panic("box type must be four bytes")
	}
	out := make([]byte, 8+payload)
	binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
	copy(out[4:8], typ)
	return out
}

func makeFragmentedMedia() []byte {
	var out []byte
	out = append(out, makeBox("ftyp", 8)...)
	out = append(out, makeBox("moov", 16)...)
	out = append(out, makeBox("styp", 8)...)
	out = append(out, makeBox("moof", 8)...)
	out = append(out, makeBox("mdat", 24)...)
	out = append(out, makeBox("emsg", 4)...)
	out = append(out, makeBox("moof", 12)...)
	out = append(out, makeBox("mdat", 32)...)
	return out
}

func TestParseBoxesAndBuildFragments(t *testing.T) {
	media := makeFragmentedMedia()
	boxes, err := ParseBoxesBytes(media)
	if err != nil {
		t.Fatalf("ParseBoxesBytes: %v", err)
	}
	if len(boxes) != 8 {
		t.Fatalf("got %d boxes, want 8: %#v", len(boxes), boxes)
	}
	if boxes[0].Start != 0 || boxes[0].Size != 16 || boxes[0].PayloadStart != 8 {
		t.Fatalf("ftyp box = %#v", boxes[0])
	}
	fragments := BuildFragments(boxes)
	if len(fragments) != 2 {
		t.Fatalf("got %d fragments, want 2: %#v", len(fragments), fragments)
	}
	if fragments[0].Start != 40 || fragments[0].End != 104 ||
		fragments[0].Moof.Start != 56 || fragments[0].Mdats[0].Start != 72 {
		t.Fatalf("fragment 0 = %#v", fragments[0])
	}
	if fragments[0].Prefix[0].Type != "styp" {
		t.Fatalf("fragment 0 prefix = %#v", fragments[0].Prefix)
	}
	if fragments[1].Start != 104 || fragments[1].End != 176 ||
		fragments[1].Moof.Start != 116 || fragments[1].Mdats[0].Start != 136 {
		t.Fatalf("fragment 1 = %#v", fragments[1])
	}
}

func TestAuditMapsRangesToMoofAndMdat(t *testing.T) {
	media := makeFragmentedMedia()
	input := strings.Join([]string{
		"#EXTM3U",
		`#EXT-X-MAP:URI="media.mp4",BYTERANGE="40@0"`,
		"#EXT-X-BYTERANGE:64@40",
		"media.mp4",
		"#EXT-X-BYTERANGE:72@104",
		"media.mp4",
		"#EXT-X-ENDLIST",
		"",
	}, "\n")
	p, err := ParsePlaylist([]byte(input))
	if err != nil {
		t.Fatalf("ParsePlaylist: %v", err)
	}
	report, err := AuditPlaylist(p, func(uri string) (Media, error) {
		return BytesMedia(media), nil
	})
	if err != nil {
		t.Fatalf("AuditPlaylist: %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("unexpected issues: %#v", report.Issues)
	}
	ranges := report.Resources[0].Ranges
	if len(ranges) != 3 {
		t.Fatalf("got %d ranges", len(ranges))
	}
	if ranges[0].Fragment != -1 || len(ranges[0].Moofs) != 0 {
		t.Fatalf("map range mapped unexpectedly: %#v", ranges[0])
	}
	if ranges[1].Fragment != 0 || ranges[1].Moofs[0].Start != 56 || ranges[1].Mdats[0].Start != 72 {
		t.Fatalf("first segment mapping = %#v", ranges[1])
	}
	if ranges[2].Fragment != 1 || ranges[2].Moofs[0].Start != 116 || ranges[2].Mdats[0].Start != 136 {
		t.Fatalf("second segment mapping = %#v", ranges[2])
	}
}

func TestRepairPlaylistOnlyChangesManifest(t *testing.T) {
	media := makeFragmentedMedia()
	mediaBefore := append([]byte(nil), media...)
	input := strings.Join([]string{
		"#EXTM3U",
		`#EXT-X-MAP:URI="media.mp4",BYTERANGE="0x20@0x0"`,
		"#EXT-X-BYTERANGE:100@0",
		"media.mp4",
		"#EXT-X-BYTERANGE:0x20@0x60",
		"media.mp4",
		"#EXT-X-ENDLIST",
		"",
	}, "\n")
	p, err := ParsePlaylist([]byte(input))
	if err != nil {
		t.Fatalf("ParsePlaylist: %v", err)
	}
	repair, err := RepairPlaylist(p, func(uri string) (Media, error) {
		return BytesMedia(media), nil
	})
	if err != nil {
		t.Fatalf("RepairPlaylist: %v", err)
	}
	if !repair.Changed || len(repair.Fixes) != 3 {
		t.Fatalf("repair = %#v, want 3 fixes", repair)
	}
	if len(repair.RemainingIssues) != 0 || len(repair.Unresolved) != 0 {
		t.Fatalf("repair leftovers: %#v", repair)
	}
	want := strings.Join([]string{
		"#EXTM3U",
		`#EXT-X-MAP:URI="media.mp4",BYTERANGE="40@0"`,
		"#EXT-X-BYTERANGE:64@40",
		"media.mp4",
		"#EXT-X-BYTERANGE:72@104",
		"media.mp4",
		"#EXT-X-ENDLIST",
		"",
	}, "\n")
	if got := string(p.Render()); got != want {
		t.Fatalf("repaired playlist:\n%s\nwant:\n%s", got, want)
	}
	if !bytes.Equal(media, mediaBefore) {
		t.Fatal("media payload was modified")
	}
}

func TestParseBoxesRejectsTruncatedBox(t *testing.T) {
	data := makeBox("moof", 8)
	data = data[:len(data)-1]
	if _, err := ParseBoxesBytes(data); err == nil {
		t.Fatal("expected truncated box error")
	}
}

func TestParseBoxesHandlesLargeSizeAndSizeZero(t *testing.T) {
	large := make([]byte, 16)
	binary.BigEndian.PutUint32(large[:4], 1)
	copy(large[4:8], "mdat")
	binary.BigEndian.PutUint64(large[8:], 16)

	sizeZero := make([]byte, 12)
	copy(sizeZero[4:8], "free")

	data := append(append([]byte(nil), large...), sizeZero...)
	boxes, err := ParseBoxesBytes(data)
	if err != nil {
		t.Fatalf("ParseBoxesBytes: %v", err)
	}
	if len(boxes) != 2 {
		t.Fatalf("got %d boxes, want 2: %#v", len(boxes), boxes)
	}
	if boxes[0].Type != "mdat" || boxes[0].HeaderSize != 16 || boxes[0].Size != 16 {
		t.Fatalf("large box = %#v", boxes[0])
	}
	if boxes[1].Type != "free" || boxes[1].Start != 16 || boxes[1].Size != 12 {
		t.Fatalf("size-zero box = %#v", boxes[1])
	}
}
