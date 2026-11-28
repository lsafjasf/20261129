package dnxprobe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func be32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func atom(typ string, payload ...[]byte) []byte {
	size := 8
	for _, p := range payload {
		size += len(p)
	}
	out := make([]byte, 8, size)
	binary.BigEndian.PutUint32(out[0:4], uint32(size))
	copy(out[4:8], typ)
	for _, p := range payload {
		out = append(out, p...)
	}
	return out
}

func makeMOV(t *testing.T, header []byte, containerCID uint32, width, height int) []byte {
	return makeMOVDepth(t, header, containerCID, width, height, 24)
}

func makeMOVDepth(t *testing.T, header []byte, containerCID uint32, width, height, depth int) []byte {
	t.Helper()
	mdat := atom("mdat", header)
	sampleOffset := uint32(8)
	sampleSize := uint32(len(header))

	entryPayload := make([]byte, 78)
	binary.BigEndian.PutUint16(entryPayload[24:26], uint16(width))
	binary.BigEndian.PutUint16(entryPayload[26:28], uint16(height))
	binary.BigEndian.PutUint16(entryPayload[74:76], uint16(depth))
	adhrPayload := append([]byte("0001"), be32(containerCID)...)
	adhrPayload = append(adhrPayload, 0, 0, 0, 0)
	entry := atom("AVdh", entryPayload, atom("ADHR", adhrPayload))

	stsdPayload := append([]byte{0, 0, 0, 0}, be32(1)...)
	stsd := atom("stsd", stsdPayload, entry)
	stco := atom("stco", []byte{0, 0, 0, 0}, be32(1), be32(sampleOffset))
	stsz := atom("stsz", []byte{0, 0, 0, 0}, be32(0), be32(1), be32(sampleSize))
	stbl := atom("stbl", stsd, stco, stsz)
	minf := atom("minf", stbl)
	hdlrPayload := append([]byte{0, 0, 0, 0}, []byte{0, 0, 0, 0}...)
	hdlrPayload = append(hdlrPayload, []byte("vide")...)
	hdlrPayload = append(hdlrPayload, make([]byte, 12)...)
	hdlr := atom("hdlr", hdlrPayload)
	mdia := atom("mdia", hdlr, minf)
	trak := atom("trak", mdia)
	moov := atom("moov", trak)
	return append(mdat, moov...)
}

func TestProbeRawAndMOV(t *testing.T) {
	header := makeHeader(t, headerSpec{
		cid: 1271, width: 1920, height: 1080, depth: 10, chroma: Chroma422,
	})
	cfg := DefaultEstimateConfig()

	raw, err := ProbeReaderAt(bytes.NewReader(header), int64(len(header)), "clip.dnx", cfg)
	if err != nil {
		t.Fatalf("raw probe: %v", err)
	}
	if raw.Profile != "DNxHR HQX" || raw.BitDepth != 10 || raw.ChromaSampling != Chroma422 || raw.Alpha {
		t.Fatalf("unexpected raw info: %+v", raw)
	}

	mov := makeMOV(t, header, 1271, 1920, 1080)
	info, err := ProbeReaderAt(bytes.NewReader(mov), int64(len(mov)), "clip.mov", cfg)
	if err != nil {
		t.Fatalf("MOV probe: %v", err)
	}
	if info.Container.CID == nil || *info.Container.CID != 1271 {
		t.Fatalf("container CID not parsed: %+v", info.Container)
	}
	if info.Width != 1920 || info.Height != 1080 || info.CID != 1271 {
		t.Fatalf("unexpected MOV info: %+v", info)
	}
	if info.Resource.NativeFrameBytes != 8634368 {
		t.Fatalf("native frame bytes = %d, want 8634368", info.Resource.NativeFrameBytes)
	}
}

func TestProbeMOVRejectsContainerMismatch(t *testing.T) {
	header := makeHeader(t, headerSpec{
		cid: 1271, width: 1920, height: 1080, depth: 10, chroma: Chroma422,
	})
	cfg := DefaultEstimateConfig()

	t.Run("CID", func(t *testing.T) {
		mov := makeMOV(t, header, 1272, 1920, 1080)
		_, err := ProbeReaderAt(bytes.NewReader(mov), int64(len(mov)), "clip.mov", cfg)
		var mismatch *InconsistencyError
		if !errors.As(err, &mismatch) || mismatch.Field != "compression ID" {
			t.Fatalf("error = %v, want compression ID inconsistency", err)
		}
	})

	t.Run("width", func(t *testing.T) {
		mov := makeMOV(t, header, 1271, 1280, 1080)
		_, err := ProbeReaderAt(bytes.NewReader(mov), int64(len(mov)), "clip.mov", cfg)
		var mismatch *InconsistencyError
		if !errors.As(err, &mismatch) || mismatch.Field != "width" {
			t.Fatalf("error = %v, want width inconsistency", err)
		}
	})
}

func TestProbeMOVContainerAlphaContradiction(t *testing.T) {
	header := makeHeader(t, headerSpec{
		cid: 1271, width: 1920, height: 1080, depth: 10, chroma: Chroma422,
	})
	mov := makeMOVDepth(t, header, 1271, 1920, 1080, 32)
	_, err := ProbeReaderAt(bytes.NewReader(mov), int64(len(mov)), "clip.mov", DefaultEstimateConfig())
	var mismatch *InconsistencyError
	if !errors.As(err, &mismatch) || mismatch.Field != "alpha presence" {
		t.Fatalf("error = %v, want alpha inconsistency", err)
	}
}

func TestProbeMOVRejectsAlphaHiddenByDepth24(t *testing.T) {
	header := makeHeader(t, headerSpec{
		cid: 1272, width: 1920, height: 1080, depth: 8, chroma: Chroma422, alpha: true,
	})
	mov := makeMOVDepth(t, header, 1272, 1920, 1080, 24)
	_, err := ProbeReaderAt(bytes.NewReader(mov), int64(len(mov)), "clip.mov", DefaultEstimateConfig())
	var mismatch *InconsistencyError
	if !errors.As(err, &mismatch) || mismatch.Field != "alpha presence" {
		t.Fatalf("error = %v, want alpha inconsistency", err)
	}
}
