package cmafswitch

import (
	"encoding/binary"
	"testing"
)

type initFixture struct {
	trackID   uint32
	timescale uint32
	width     uint16
	height    uint16
	profile   byte
	level     byte
	config    []byte
}

func makeInit(t *testing.T, f initFixture) []byte {
	t.Helper()
	if f.trackID == 0 {
		f.trackID = 1
	}
	if f.timescale == 0 {
		f.timescale = 90000
	}
	if f.width == 0 {
		f.width = 1920
	}
	if f.height == 0 {
		f.height = 1080
	}
	if f.profile == 0 {
		f.profile = 100
	}
	if f.level == 0 {
		f.level = 40
	}
	if f.config == nil {
		f.config = []byte{1, f.profile, 0, f.level, 0xff, 0xe1}
	}
	return makeCodecInit(f, "avc1", "avcC")
}

func makeCodecInit(f initFixture, entryType, configType string) []byte {
	config := makeBox(configType, f.config)
	sampleEntry := makeBox(entryType, append(visualSampleEntry(f.width, f.height), config...))
	stsd := fullBox("stsd", 0, 0, append(be32(1), sampleEntry...))
	stbl := makeBox("stbl", stsd)
	minf := makeBox("minf", stbl)
	mdhd := fullBox("mdhd", 0, 0, mdhdPayload(f.timescale))
	hdlr := fullBox("hdlr", 0, 0, hdlrPayload())
	mdia := makeBox("mdia", concat(hdlr, mdhd, minf))
	tkhd := fullBox("tkhd", 0, 3, tkhdPayload(f.trackID, f.width, f.height))
	trak := makeBox("trak", concat(tkhd, mdia))
	moov := makeBox("moov", trak)
	ftyp := makeBox("ftyp", concat([]byte("iso6"), be32(0), []byte("iso6cmfc")))
	return concat(ftyp, moov)
}

func visualSampleEntry(width, height uint16) []byte {
	out := make([]byte, 78)
	binary.BigEndian.PutUint16(out[6:8], 1)
	binary.BigEndian.PutUint16(out[24:26], width)
	binary.BigEndian.PutUint16(out[26:28], height)
	binary.BigEndian.PutUint16(out[40:42], 1)
	binary.BigEndian.PutUint16(out[74:76], 0x18)
	return out
}

func tkhdPayload(trackID uint32, width, height uint16) []byte {
	out := make([]byte, 80)
	binary.BigEndian.PutUint32(out[8:12], trackID)
	binary.BigEndian.PutUint32(out[72:76], uint32(width)<<16)
	binary.BigEndian.PutUint32(out[76:80], uint32(height)<<16)
	return out
}

func mdhdPayload(timescale uint32) []byte {
	out := make([]byte, 16)
	binary.BigEndian.PutUint32(out[8:12], timescale)
	return out
}

func hdlrPayload() []byte {
	return hdlrPayloadType("vide")
}

func hdlrPayloadType(handler string) []byte {
	out := make([]byte, 24)
	copy(out[4:8], handler)
	return out
}

func makeBox(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func fullBox(typ string, version byte, flags uint32, payload []byte) []byte {
	head := make([]byte, 4)
	head[0] = version
	head[1] = byte(flags >> 16)
	head[2] = byte(flags >> 8)
	head[3] = byte(flags)
	return makeBox(typ, append(head, payload...))
}

func concat(parts ...[]byte) []byte {
	total := 0
	for _, part := range parts {
		total += len(part)
	}
	out := make([]byte, 0, total)
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func be32(value uint32) []byte {
	out := make([]byte, 4)
	binary.BigEndian.PutUint32(out, value)
	return out
}

func TestParseInit(t *testing.T) {
	data := makeInit(t, initFixture{profile: 100, level: 40})
	info, err := ParseInit(data)
	if err != nil {
		t.Fatal(err)
	}
	if info.Track.ID != 1 || info.Track.Handler != "vide" {
		t.Fatalf("unexpected track: %+v", info.Track)
	}
	if info.Track.Timescale != 90000 {
		t.Fatalf("timescale = %d", info.Track.Timescale)
	}
	if got := info.Track.DisplayResolution.String(); got != "1920x1080" {
		t.Fatalf("resolution = %s", got)
	}
	if info.Track.Codec.String != "avc1.640028" {
		t.Fatalf("codec = %s", info.Track.Codec.String)
	}
	if info.MajorBrand != "iso6" {
		t.Fatalf("major brand = %q", info.MajorBrand)
	}
}

func TestParseCodecConfigurationFamilies(t *testing.T) {
	tests := []struct {
		name       string
		entry      string
		configType string
		config     []byte
		codec      string
		profile    string
	}{
		{
			name: "hevc", entry: "hvc1", configType: "hvcC",
			config: []byte{1, 0x01, 0x60, 0, 0, 0, 0, 0, 0, 0, 0, 0, 93},
			codec:  "hvc1.1.60000000.L93", profile: "Main",
		},
		{
			name: "vp9", entry: "vp09", configType: "vpcC",
			config: []byte{0, 0, 0, 0, 0, 10, 0x82, 0, 0, 0, 0, 0},
			codec:  "vp09.00.10.08", profile: "Profile 0",
		},
		{
			name: "av1", entry: "av01", configType: "av1C",
			config: []byte{0x81, 0x08, 0, 0},
			codec:  "av01.0.8", profile: "Main",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fixture := initFixture{
				trackID: 1, timescale: 90000, width: 1920, height: 1080,
				config: tc.config,
			}
			info, err := ParseInit(makeCodecInit(fixture, tc.entry, tc.configType))
			if err != nil {
				t.Fatal(err)
			}
			if info.Track.Codec.String != tc.codec {
				t.Fatalf("codec = %q, want %q", info.Track.Codec.String, tc.codec)
			}
			if info.Track.Codec.Profile != tc.profile {
				t.Fatalf("profile = %q, want %q", info.Track.Codec.Profile, tc.profile)
			}
		})
	}
}
