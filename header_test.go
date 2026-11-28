package dnxprobe

import (
	"encoding/binary"
	"errors"
	"testing"
)

type headerSpec struct {
	cid       uint32
	width     int
	height    int
	depth     int
	chroma    ChromaSampling
	alpha     bool
	lla       bool
	pma       bool
	rgb       bool
	hvn       int
	interlace bool
}

func makeHeader(t *testing.T, spec headerSpec) []byte {
	t.Helper()
	if spec.hvn == 0 {
		spec.hvn = expectedHVN(spec.cid)
	}
	mbHeight := (spec.height + 15) / 16
	headerSize := baseHeaderSize
	if mbHeight > 68 {
		headerSize = 0x170 + mbHeight*4
	}
	const payloadSize = 4096
	buf := make([]byte, headerSize+payloadSize)
	binary.BigEndian.PutUint32(buf[0:4], uint32(headerSize))
	buf[4] = byte(spec.hvn)
	buf[5] = 0x01
	if spec.interlace && spec.cid != 1260 {
		buf[5] = 0x02
	}
	buf[6] = 0x80
	if spec.cid == 1260 {
		buf[6] |= 0x20
	}
	buf[7] = 0xa0
	if spec.alpha {
		buf[7] |= 0x01
	}
	if spec.lla {
		buf[7] |= 0x02
	}
	if spec.pma {
		buf[7] |= 0x04
	}
	binary.BigEndian.PutUint16(buf[0x18:0x1a], uint16(spec.height))
	binary.BigEndian.PutUint16(buf[0x1a:0x1c], uint16(spec.width))
	binary.BigEndian.PutUint16(buf[0x1d:0x1f], uint16(spec.height))

	depthCode := byte(0)
	switch spec.depth {
	case 8:
		depthCode = 1
	case 10:
		depthCode = 2
	case 12:
		depthCode = 3
	default:
		depthCode = 0
	}
	buf[0x21] = depthCode<<5 | 0x18
	buf[0x22] = 0x88
	if spec.interlace {
		buf[0x22] |= 0x04
	}
	binary.BigEndian.PutUint32(buf[0x28:0x2c], spec.cid)

	controlB := byte(0x80)
	switch spec.chroma {
	case Chroma420:
		controlB |= 0x20
	case Chroma444:
		controlB |= 0x40
	}
	if spec.rgb {
		controlB |= 0x01
	}
	buf[0x2c] = controlB
	if spec.interlace && spec.cid != 1260 {
		buf[0x2c] &^= 0x80
	}

	binary.BigEndian.PutUint16(buf[0x16c:0x16e], uint16(mbHeight))
	for i := 0; i < mbHeight; i++ {
		binary.BigEndian.PutUint32(buf[0x170+i*4:], uint32(i*16))
	}
	return buf
}

func TestParseFrameHeaderValid(t *testing.T) {
	tests := []struct {
		name string
		spec headerSpec
	}{
		{"DNxHR 444 10-bit alpha", headerSpec{cid: 1270, width: 3840, height: 2160, depth: 10, chroma: Chroma444, alpha: true, rgb: true}},
		{"DNxHR 444 12-bit RLE alpha", headerSpec{cid: 1270, width: 1920, height: 1080, depth: 12, chroma: Chroma444, alpha: true, lla: true}},
		{"DNxHR HQX 10-bit", headerSpec{cid: 1271, width: 1920, height: 1080, depth: 10, chroma: Chroma422}},
		{"DNxHR HQX 12-bit", headerSpec{cid: 1271, width: 1920, height: 1080, depth: 12, chroma: Chroma422}},
		{"DNxHR HQ 8-bit", headerSpec{cid: 1272, width: 1280, height: 720, depth: 8, chroma: Chroma422}},
		{"DNxHR SQ 420", headerSpec{cid: 1273, width: 1920, height: 1080, depth: 8, chroma: Chroma420}},
		{"DNxHR LB", headerSpec{cid: 1274, width: 4096, height: 2160, depth: 8, chroma: Chroma422}},
		{"DNxHD 10-bit", headerSpec{cid: 1235, width: 1920, height: 1080, depth: 10, chroma: Chroma422}},
		{"DNxHD 1260 frame-coded interlaced", headerSpec{cid: 1260, width: 1440, height: 1080, depth: 8, chroma: Chroma422, interlace: true}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h, err := ParseFrameHeader(makeHeader(t, tc.spec))
			if err != nil {
				t.Fatalf("ParseFrameHeader: %v", err)
			}
			if h.CID != tc.spec.cid || h.Width != tc.spec.width || h.Height != tc.spec.height {
				t.Fatalf("unexpected geometry: %+v", h)
			}
			if h.BitDepth != tc.spec.depth {
				t.Fatalf("bit depth = %d, want %d", h.BitDepth, tc.spec.depth)
			}
			if h.ChromaSampling != tc.spec.chroma {
				t.Fatalf("chroma = %s, want %s", h.ChromaSampling, tc.spec.chroma)
			}
			if h.Alpha != tc.spec.alpha {
				t.Fatalf("alpha = %v, want %v", h.Alpha, tc.spec.alpha)
			}
			if tc.spec.lla && h.AlphaCompression != AlphaRLE {
				t.Fatalf("alpha compression = %s, want RLE", h.AlphaCompression)
			}
			if tc.spec.alpha && !tc.spec.lla && h.AlphaCompression != AlphaDCT {
				t.Fatalf("alpha compression = %s, want DCT", h.AlphaCompression)
			}
		})
	}
}

func TestParseFrameHeaderRejectsContradictions(t *testing.T) {
	tests := []struct {
		name   string
		mutate func([]byte)
	}{
		{
			name: "HQX cannot be 8-bit",
			mutate: func(b []byte) {
				b[0x21] = 1<<5 | 0x18
			},
		},
		{
			name: "HQ cannot be 10-bit",
			mutate: func(b []byte) {
				b[0x21] = 2<<5 | 0x18
			},
		},
		{
			name: "HQX cannot be 4:4:4",
			mutate: func(b []byte) {
				b[0x2c] = 0xc0
			},
		},
		{
			name: "LB cannot carry alpha",
			mutate: func(b []byte) {
				b[7] |= 1
			},
		},
		{
			name: "lossless alpha requires CID 1270",
			mutate: func(b []byte) {
				b[7] |= 3
			},
		},
		{
			name: "wrong header version",
			mutate: func(b []byte) {
				b[4] = 1
			},
		},
		{
			name: "reserved SSC code",
			mutate: func(b []byte) {
				b[0x2c] |= 0x60
			},
		},
		{
			name: "RGB on 4:2:2 profile",
			mutate: func(b []byte) {
				b[0x2c] |= 1
			},
		},
		{
			name: "premultiplied alpha without alpha",
			mutate: func(b []byte) {
				b[7] |= 4
			},
		},
	}

	base := headerSpec{cid: 1271, width: 1920, height: 1080, depth: 10, chroma: Chroma422}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			header := makeHeader(t, base)
			switch tc.name {
			case "LB cannot carry alpha":
				header = makeHeader(t, headerSpec{cid: 1274, width: 1920, height: 1080, depth: 8, chroma: Chroma422})
			case "lossless alpha requires CID 1270":
				header = makeHeader(t, headerSpec{cid: 1272, width: 1920, height: 1080, depth: 8, chroma: Chroma422})
			case "HQ cannot be 10-bit":
				header = makeHeader(t, headerSpec{cid: 1272, width: 1920, height: 1080, depth: 8, chroma: Chroma422})
			}
			tc.mutate(header)
			if _, err := ParseFrameHeader(header); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestParseFrameHeaderAcceptsInterlacedFieldHeight(t *testing.T) {
	header := makeHeader(t, headerSpec{
		cid: 1242, width: 1920, height: 540, depth: 8, chroma: Chroma422, interlace: true,
	})
	h, err := ParseFrameHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Interlaced || !h.FieldEncoded || h.StoredHeight != 540 || h.Height != 1080 {
		t.Fatalf("unexpected interlaced geometry: %+v", h)
	}
}

func TestParseFrameHeaderRejectsTruncatedScanTable(t *testing.T) {
	header := makeHeader(t, headerSpec{cid: 1271, width: 1920, height: 1080, depth: 10, chroma: Chroma422})
	_, err := ParseFrameHeader(header[:0x180])
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", err)
	}
}

func TestKnownMaximumCodingUnitSizes(t *testing.T) {
	tests := map[uint32]uint64{
		1256: 1835008,
		1259: 417792,
		1260: 835584,
		1274: 188416,
	}
	for cid, want := range tests {
		if got := maxCompressedFrameSize(cid, 1920, 1080); got != want {
			t.Fatalf("CID %d: max frame = %d, want %d", cid, got, want)
		}
	}
}
