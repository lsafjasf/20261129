package mpls

import (
	"encoding/binary"
	"testing"
)

type stnRow struct {
	entry []byte
	attrs []byte
}

// buildMPLS assembles a minimal but spec-shaped playlist with one
// PlayItem. counts has 8 entries; rows are consumed in count order.
func buildMPLS(clip string, counts [8]byte, rows []stnRow) []byte {
	var stn []byte
	stn = append(stn, 0, 0) // length placeholder
	stn = append(stn, 0, 0) // reserved
	stn = append(stn, counts[:]...)
	stn = append(stn, make([]byte, 5)...)
	for _, row := range rows {
		stn = append(stn, row.entry...)
		stn = append(stn, row.attrs...)
	}
	binary.BigEndian.PutUint16(stn[0:2], uint16(len(stn)-2))

	var item []byte
	item = append(item, 0, 0) // length placeholder
	item = append(item, []byte(clip)...)
	item = append(item, []byte("M2TS")...)
	item = append(item, 0, 0)               // flags: not multi-angle
	item = append(item, 0)                  // ref_to_STC_id
	item = append(item, make([]byte, 8)...) // IN/OUT time
	item = append(item, make([]byte, 8)...) // UO mask
	item = append(item, 0)                  // random access flag
	item = append(item, 0)                  // still mode: none
	item = append(item, stn...)
	binary.BigEndian.PutUint16(item[0:2], uint16(len(item)-2))

	var pl []byte
	pl = append(pl, make([]byte, 4)...) // PlayList length
	pl = append(pl, 0, 0)               // reserved
	pl = append(pl, 0, 1)               // 1 PlayItem
	pl = append(pl, 0, 0)               // 0 SubPaths
	pl = append(pl, item...)
	binary.BigEndian.PutUint32(pl[0:4], uint32(len(pl)-4))

	var out []byte
	out = append(out, []byte("MPLS0200")...)
	out = append(out, 0, 0, 0, 0x14) // playlist starts at 0x14
	out = append(out, make([]byte, 8)...)
	out = append(out, pl...)
	return out
}

func audioRow(pid uint16, coding byte, lang string) stnRow {
	return stnRow{
		entry: []byte{3, 0x01, byte(pid >> 8), byte(pid)},
		attrs: []byte{5, coding, 0x13, lang[0], lang[1], lang[2]},
	}
}

func subRow(pid uint16, lang string) stnRow {
	return stnRow{
		entry: []byte{3, 0x01, byte(pid >> 8), byte(pid)},
		attrs: []byte{4, 0x90, lang[0], lang[1], lang[2]},
	}
}

func videoRow(pid uint16) stnRow {
	return stnRow{
		entry: []byte{3, 0x01, byte(pid >> 8), byte(pid)},
		attrs: []byte{3, 0x1B, 0x24, 0x30},
	}
}

func TestParsePlaylist(t *testing.T) {
	counts := [8]byte{1, 2, 2}
	data := buildMPLS("00001", counts, []stnRow{
		videoRow(0x1011),
		audioRow(0x1100, 0x81, "eng"),
		audioRow(0x1101, 0x83, "jpn"),
		subRow(0x1200, "eng"),
		subRow(0x1201, "jpn"),
	})
	pl, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if pl.Version != "0200" {
		t.Errorf("version = %q", pl.Version)
	}
	if len(pl.PlayItems) != 1 {
		t.Fatalf("playitems = %d", len(pl.PlayItems))
	}
	item := pl.PlayItems[0]
	if item.ClipFile != "00001" {
		t.Errorf("clip = %q", item.ClipFile)
	}
	audio := item.STN.ByKind(KindAudio)
	if len(audio) != 2 {
		t.Fatalf("audio streams = %d", len(audio))
	}
	if !audio[0].Default || audio[1].Default {
		t.Errorf("default flags wrong: %+v", audio)
	}
	if audio[1].Entry.PID != 0x1101 || audio[1].Attrs.Language != "jpn" {
		t.Errorf("audio[1] = pid 0x%04X lang %q", audio[1].Entry.PID, audio[1].Attrs.Language)
	}
	subs := item.STN.ByKind(KindSubtitle)
	if len(subs) != 2 || subs[0].Attrs.Language != "eng" {
		t.Errorf("subs = %+v", subs)
	}
	if audio[0].Attrs.CodingType != 0x81 {
		t.Errorf("coding = 0x%02X", audio[0].Attrs.CodingType)
	}
}

func TestParseBadMagic(t *testing.T) {
	if _, err := Parse([]byte("NOPE0200........")); err == nil {
		t.Fatal("expected error for bad magic")
	}
}
