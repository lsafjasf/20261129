package dnxprobe

import (
	"encoding/binary"
	"testing"
)

func mxfLocal(tag uint16, value []byte) []byte {
	out := make([]byte, 4+len(value))
	binary.BigEndian.PutUint16(out[0:2], tag)
	binary.BigEndian.PutUint16(out[2:4], uint16(len(value)))
	copy(out[4:], value)
	return out
}

func TestMergeMXFCDCIDescriptor(t *testing.T) {
	payload := append(mxfLocal(0x3203, be32(4096)), mxfLocal(0x3202, be32(2160))...)
	payload = append(payload, mxfLocal(0x3301, be32(10))...)
	payload = append(payload, mxfLocal(0x3302, be32(2))...)
	payload = append(payload, mxfLocal(0x3308, be32(1))...)
	var desc mxfDescriptor
	if err := mergeMXFDescriptor(payload, 0x28, &desc); err != nil {
		t.Fatal(err)
	}
	chroma, err := mxfChroma(desc.hSubsampling, desc.vSubsampling)
	if err != nil {
		t.Fatal(err)
	}
	if desc.width == nil || *desc.width != 4096 || desc.height == nil || *desc.height != 2160 {
		t.Fatalf("bad geometry: %+v", desc)
	}
	if desc.componentDepth == nil || *desc.componentDepth != 10 || chroma != string(Chroma422) {
		t.Fatalf("bad video descriptor: %+v chroma=%s", desc, chroma)
	}
}

func TestMergeMXFDescriptorRejectsConflicts(t *testing.T) {
	var desc mxfDescriptor
	if err := mergeMXFDescriptor(mxfLocal(0x3203, be32(1920)), 0x28, &desc); err != nil {
		t.Fatal(err)
	}
	if err := mergeMXFDescriptor(mxfLocal(0x3203, be32(1280)), 0x28, &desc); err == nil {
		t.Fatal("expected conflicting width to be rejected")
	}
}

func TestMXFPictureCodingCID(t *testing.T) {
	tests := []struct {
		tail byte
		cid  uint32
	}{
		{0x24, 1270}, {0x25, 1271}, {0x26, 1272}, {0x27, 1273}, {0x28, 1274}, {0x29, 0},
	}
	for _, tc := range tests {
		ul := []byte{0x06, 0x0e, 0x2b, 0x34, 0x04, 0x01, 0x01, 0x0a, 0x04, 0x01, 0x02, 0x02, 0x71, tc.tail, 0, 0}
		if got := mxfDNxHRCID(ul); got != tc.cid {
			t.Fatalf("tail 0x%02x: got CID %d, want %d", tc.tail, got, tc.cid)
		}
	}
}
