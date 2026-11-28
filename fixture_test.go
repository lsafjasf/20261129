package cenc

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"testing"
)

type fixtureSample struct {
	plain      []byte
	key        []byte
	iv         []byte
	subsamples []Subsample
	groupIndex uint32
}

func testBox(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out, uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func testFullBox(typ string, version byte, flags uint32, body []byte) []byte {
	payload := make([]byte, 4+len(body))
	payload[0] = version
	payload[1] = byte(flags >> 16)
	payload[2] = byte(flags >> 8)
	payload[3] = byte(flags)
	copy(payload[4:], body)
	return testBox(typ, payload)
}

func testU16(v uint16) []byte {
	b := make([]byte, 2)
	binary.BigEndian.PutUint16(b, v)
	return b
}

func testU32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func testConcat(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

func buildInit(trackID uint32, defaultKID KeyID) []byte {
	return buildInitWithStbl(trackID, defaultKID, nil)
}

func buildInitWithStbl(trackID uint32, defaultKID KeyID, extraStbl []byte) []byte {
	ftyp := testBox("ftyp", testConcat([]byte("isom"), testU32(0), []byte("isomiso6")))
	tkhdBody := make([]byte, 80)
	copy(tkhdBody[8:12], testU32(trackID))
	tkhd := testFullBox("tkhd", 0, 0, tkhdBody)

	tencBody := make([]byte, 20)
	tencBody[2] = 1
	tencBody[3] = 16
	copy(tencBody[4:], defaultKID[:])
	tenc := testFullBox("tenc", 1, 0, tencBody)
	schm := testFullBox("schm", 0, 0, testConcat([]byte("cenc"), testU32(0x00010000)))
	sinf := testBox("sinf", testConcat(
		testBox("frma", []byte("avc1")),
		schm,
		testBox("schi", tenc),
	))
	encvBody := make([]byte, 78)
	encv := testBox("encv", append(encvBody, sinf...))
	stsd := testFullBox("stsd", 0, 0, testConcat(testU32(1), encv))
	stbl := testBox("stbl", testConcat(stsd, extraStbl))
	mdia := testBox("mdia", testBox("minf", stbl))
	trak := testBox("trak", testConcat(tkhd, mdia))
	trex := testFullBox("trex", 0, 0, testConcat(
		testU32(trackID), testU32(1), testU32(0), testU32(0), testU32(0),
	))
	moov := testBox("moov", testConcat(trak, testBox("mvex", trex)))
	return testConcat(ftyp, moov)
}

func buildFragment(t *testing.T, trackID uint32, groupKID KeyID, samples []fixtureSample) ([]byte, []byte) {
	t.Helper()
	groupEntry := make([]byte, 20)
	groupEntry[2] = 1
	groupEntry[3] = 16
	copy(groupEntry[4:], groupKID[:])
	sgpd := testFullBox("sgpd", 1, 0, testConcat(
		[]byte("seig"), testU32(20), testU32(1), groupEntry,
	))
	sbgpBody := testConcat([]byte("seig"), testU32(uint32(len(samples))))
	for _, sample := range samples {
		sbgpBody = testConcat(sbgpBody, testU32(1), testU32(sample.groupIndex))
	}
	sbgp := testFullBox("sbgp", 0, 0, sbgpBody)

	var sencEntries, sampleSizes, saizSizes, sampleData []byte
	for _, sample := range samples {
		sampleSizes = testConcat(sampleSizes, testU32(uint32(len(sample.plain))))
		entry := testConcat(sample.iv, testU16(uint16(len(sample.subsamples))))
		for _, subsample := range sample.subsamples {
			entry = testConcat(entry, testU16(subsample.ClearBytes), testU32(subsample.ProtectedBytes))
		}
		sencEntries = testConcat(sencEntries, entry)
		saizSizes = append(saizSizes, byte(len(entry)))
		sampleData = append(sampleData, encryptCENC(t, sample.plain, sample.key, sample.iv, sample.subsamples)...)
	}
	trun := testFullBox("trun", 0, 0x000201, testConcat(
		testU32(uint32(len(samples))), testU32(0), sampleSizes,
	))
	tfhd := testFullBox("tfhd", 0, 0x020000, testU32(trackID))
	saiz := testFullBox("saiz", 0, 0, testConcat(
		[]byte{0}, testU32(uint32(len(samples))), saizSizes,
	))
	saio := testFullBox("saio", 0, 0, testConcat(testU32(1), testU32(0)))
	senc := testFullBox("senc", 0, 0x000002, testConcat(
		testU32(uint32(len(samples))), sencEntries,
	))
	traf := testBox("traf", testConcat(tfhd, trun, sgpd, sbgp, saiz, saio, senc))
	moof := testBox("moof", testConcat(testFullBox("mfhd", 0, 0, testU32(1)), traf))

	saioType := bytes.Index(moof, []byte("saio"))
	saioField := saioType - 4 + 16
	sencType := bytes.Index(moof, []byte("senc"))
	sencStart := sencType - 4
	auxStart := sencStart + 16
	binary.BigEndian.PutUint32(moof[saioField:saioField+4], uint32(auxStart))

	trunType := bytes.Index(moof, []byte("trun"))
	trunField := trunType - 4 + 16
	binary.BigEndian.PutUint32(moof[trunField:trunField+4], uint32(len(moof)+8))
	return moof, sampleData
}

func encryptCENC(t *testing.T, plain, key, iv []byte, subsamples []Subsample) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := append([]byte(nil), plain...)
	stream := cipher.NewCTR(block, iv)
	off := 0
	for _, subsample := range subsamples {
		off += int(subsample.ClearBytes)
		end := off + int(subsample.ProtectedBytes)
		stream.XORKeyStream(out[off:end], out[off:end])
		off = end
	}
	return out
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}
