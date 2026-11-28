package fmp4

import (
	"encoding/binary"
	"math/rand"
	"testing"
)

func be32(v uint32) []byte {
	out := make([]byte, 4)
	binary.BigEndian.PutUint32(out, v)
	return out
}

func be64(v uint64) []byte {
	out := make([]byte, 8)
	binary.BigEndian.PutUint64(out, v)
	return out
}

func makeBox(typ string, payload []byte) []byte {
	out := make([]byte, boxHeaderSize+len(payload))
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

func testInit() []byte {
	ftyp := makeBox("ftyp", concat([]byte("isom"), be32(0x200), []byte("isomiso2mp41")))
	moov := makeBox("moov", makeBox("mvhd", make([]byte, 100)))
	return concat(ftyp, moov)
}

func makeMoof(seq, trackID uint32, base uint64, sizes, durations []uint32) []byte {
	if len(sizes) != len(durations) {
		panic("sizes and durations must have the same length")
	}
	mfhd := fullBox("mfhd", 0, 0, be32(seq))
	tfhd := fullBox("tfhd", 0, 0, be32(trackID))

	var tfdt []byte
	if base > 0xffffffff {
		tfdt = fullBox("tfdt", 1, 0, be64(base))
	} else {
		tfdt = fullBox("tfdt", 0, 0, be32(uint32(base)))
	}

	sampleTable := make([]byte, 0, 12*len(sizes))
	for i := range sizes {
		sampleTable = append(sampleTable, be32(durations[i])...)
		sampleTable = append(sampleTable, be32(sizes[i])...)
	}
	trun := fullBox("trun", 0, trunSampleDuration|trunSampleSize,
		concat(be32(uint32(len(sizes))), sampleTable))
	traf := makeBox("traf", concat(tfhd, tfdt, trun))
	return makeBox("moof", concat(mfhd, traf))
}

func makeFragment(seq, trackID uint32, base uint64, sizes, durations []uint32, payload []byte) []byte {
	return concat(makeMoof(seq, trackID, base, sizes, durations), makeBox("mdat", payload))
}

func randomBytes(t *testing.T, r *rand.Rand, n int) []byte {
	t.Helper()
	out := make([]byte, n)
	if _, err := r.Read(out); err != nil {
		t.Fatal(err)
	}
	return out
}

type generatedFragment struct {
	bytes     []byte
	sizes     []uint32
	durations []uint32
	payload   []byte
}

func generateFragment(t *testing.T, r *rand.Rand, seq, trackID uint32, base uint64, sampleCount int, maxSampleSize uint32) generatedFragment {
	t.Helper()
	sizes := make([]uint32, sampleCount)
	durations := make([]uint32, sampleCount)
	var total int
	for i := range sizes {
		sizes[i] = 1 + uint32(r.Intn(int(maxSampleSize)))
		durations[i] = 1 + uint32(r.Intn(90))
		total += int(sizes[i])
	}
	payload := randomBytes(t, r, total)
	return generatedFragment{
		bytes:     makeFragment(seq, trackID, base, sizes, durations, payload),
		sizes:     sizes,
		durations: durations,
		payload:   payload,
	}
}

func sumDurations(durations []uint32) uint64 {
	var total uint64
	for _, duration := range durations {
		total += uint64(duration)
	}
	return total
}
