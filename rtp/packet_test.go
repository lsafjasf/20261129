package rtp

import (
	"bytes"
	"testing"
)

func buildPacket(ssrc uint32, seq uint16, ts uint32, payload []byte) []byte {
	buf := make([]byte, 12+len(payload))
	buf[0] = 0x80 // V=2
	buf[1] = 96
	buf[2] = byte(seq >> 8)
	buf[3] = byte(seq)
	buf[4] = byte(ts >> 24)
	buf[5] = byte(ts >> 16)
	buf[6] = byte(ts >> 8)
	buf[7] = byte(ts)
	buf[8] = byte(ssrc >> 24)
	buf[9] = byte(ssrc >> 16)
	buf[10] = byte(ssrc >> 8)
	buf[11] = byte(ssrc)
	copy(buf[12:], payload)
	return buf
}

func TestParseBasic(t *testing.T) {
	raw := buildPacket(0x11223344, 1000, 9999, []byte("payload"))
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Version != 2 || p.PayloadType != 96 {
		t.Fatalf("unexpected header: %+v", p)
	}
	if p.SequenceNumber != 1000 || p.Timestamp != 9999 || p.SSRC != 0x11223344 {
		t.Fatalf("unexpected fields: %+v", p)
	}
	if !bytes.Equal(p.Payload, []byte("payload")) {
		t.Fatalf("payload mismatch: %x", p.Payload)
	}
}

func TestParsePadding(t *testing.T) {
	raw := buildPacket(1, 1, 1, []byte("x"))
	raw[0] |= 0x20
	raw = append(raw, 0, 0, 0, 4) // 4 padding bytes, length field incl. itself
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !p.Padding || p.PaddingLen != 4 {
		t.Fatalf("padding not parsed: %+v", p)
	}
	if !bytes.Equal(p.Payload, []byte("x")) {
		t.Fatalf("payload should exclude padding: %x", p.Payload)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse(nil); err != ErrEmptyPacket {
		t.Fatalf("empty: %v", err)
	}
	raw := make([]byte, 12)
	raw[0] = 0x40 // V=1, full header length so version is checked first
	if _, err := Parse(raw); err != ErrBadVersion {
		t.Fatalf("version: %v", err)
	}
	raw = buildPacket(1, 1, 1, nil)
	raw[0] |= 0x20
	raw = append(raw, 99) // impossible padding length
	if _, err := Parse(raw); err != ErrBadPadding {
		t.Fatalf("padding: %v", err)
	}
}

func TestEqualContent(t *testing.T) {
	a, _ := Parse(buildPacket(7, 5, 42, []byte("same")))
	b, _ := Parse(buildPacket(7, 5, 42, []byte("same")))
	if !EqualContent(a, b) {
		t.Fatal("identical packets should be equal")
	}

	diff, _ := Parse(buildPacket(7, 5, 42, []byte("different")))
	if EqualContent(a, diff) {
		t.Fatal("payload difference must be a content conflict")
	}

	tsDiff, _ := Parse(buildPacket(7, 5, 43, []byte("same")))
	if EqualContent(a, tsDiff) {
		t.Fatal("timestamp difference must be a content conflict")
	}
}
