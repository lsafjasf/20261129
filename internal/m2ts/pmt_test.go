package m2ts

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// tsPacket wraps a payload-unit-start section into one 188-byte TS packet.
func tsPacket(pid uint16, section []byte) []byte {
	pkt := make([]byte, tsPacketSize)
	pkt[0] = syncByte
	pkt[1] = 0x40 | byte(pid>>8) // payload_unit_start + pid high
	pkt[2] = byte(pid)
	pkt[3] = 0x10 // payload only
	pkt[4] = 0x00 // pointer field
	n := copy(pkt[5:], section)
	for i := 5 + n; i < tsPacketSize; i++ {
		pkt[i] = 0xFF
	}
	return pkt
}

func bdav(packets ...[]byte) []byte {
	var out []byte
	for _, p := range packets {
		out = append(out, 0x00, 0x00, 0x00, 0x00) // TP_extra_header
		out = append(out, p...)
	}
	return out
}

func buildPAT(pmtPID uint16) []byte {
	sec := make([]byte, 16)
	sec[0] = 0x00
	binary.BigEndian.PutUint16(sec[1:3], 0xB000|13) // section_length
	binary.BigEndian.PutUint16(sec[3:5], 1)         // ts id
	sec[5] = 0xC1
	binary.BigEndian.PutUint16(sec[8:10], 1)              // program 1
	binary.BigEndian.PutUint16(sec[10:12], 0xE000|pmtPID) // pmt pid
	return sec
}

type esRow struct {
	streamType byte
	pid        uint16
	lang       string // "" means no descriptor
}

func buildPMT(rows []esRow) []byte {
	var es []byte
	for _, r := range rows {
		var desc []byte
		if r.lang != "" {
			desc = append(desc, 0x0A, 4, r.lang[0], r.lang[1], r.lang[2], 0x00)
		}
		row := []byte{r.streamType, 0xE0 | byte(r.pid>>8), byte(r.pid),
			byte(0xF0 | (len(desc) >> 8)), byte(len(desc))}
		es = append(es, append(row, desc...)...)
	}
	secLen := 9 + 2 + len(es) + 4 // fixed + program_info_len + es + crc
	sec := make([]byte, 3+secLen)
	sec[0] = 0x02
	binary.BigEndian.PutUint16(sec[1:3], 0xB000|uint16(secLen))
	binary.BigEndian.PutUint16(sec[3:5], 1) // program number
	sec[5] = 0xC1
	binary.BigEndian.PutUint16(sec[8:10], 0xE000|0x1011) // PCR pid
	binary.BigEndian.PutUint16(sec[10:12], 0xF000)       // program info len 0
	copy(sec[12:], es)
	return sec
}

func TestParseProgramMap(t *testing.T) {
	rows := []esRow{
		{0x1B, 0x1011, ""},
		{0x81, 0x1100, "eng"},
		{0x83, 0x1101, "jpn"},
		{0x90, 0x1200, "eng"},
	}
	stream := bdav(tsPacket(0, buildPAT(0x0100)), tsPacket(0x0100, buildPMT(rows)))
	pm, err := ParseProgramMap(bytes.NewReader(stream))
	if err != nil {
		t.Fatalf("ParseProgramMap: %v", err)
	}
	if pm.ProgramNumber != 1 || pm.PCRPID != 0x1011 {
		t.Errorf("pm = %+v", pm)
	}
	if len(pm.Streams) != 4 {
		t.Fatalf("streams = %d", len(pm.Streams))
	}
	if !pm.HasPID(0x1101) || pm.HasPID(0x9999) {
		t.Errorf("HasPID wrong")
	}
	if lang, ok := pm.LanguageFor(0x1101); !ok || lang != "jpn" {
		t.Errorf("LanguageFor = %q,%v", lang, ok)
	}
	if lang, _ := pm.LanguageFor(0x1011); lang != "" {
		t.Errorf("video lang = %q, want empty", lang)
	}
}

func TestParseProgramMapNoPMT(t *testing.T) {
	stream := bdav(tsPacket(0, buildPAT(0x0100)))
	if _, err := ParseProgramMap(bytes.NewReader(stream)); err == nil {
		t.Fatal("expected error when PMT never arrives")
	}
}
