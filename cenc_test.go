package cenc

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestSubsampleSampleGroupAndKeyIndex(t *testing.T) {
	keyA, keyB := randomBytes(t, 16), randomBytes(t, 16)
	kidA, kidB := randomBytes(t, 16), randomBytes(t, 16)
	var trackKID, groupKID KeyID
	copy(trackKID[:], kidA)
	copy(groupKID[:], kidB)

	samples := []fixtureSample{
		{
			plain: randomBytes(t, 80), key: keyB, iv: randomBytes(t, 16),
			subsamples: []Subsample{
				{ClearBytes: 5, ProtectedBytes: 31},
				{ClearBytes: 4, ProtectedBytes: 40},
			},
			groupIndex: 1,
		},
		{
			plain: randomBytes(t, 88), key: keyA, iv: randomBytes(t, 16),
			subsamples: []Subsample{
				{ClearBytes: 8, ProtectedBytes: 48},
				{ClearBytes: 6, ProtectedBytes: 26},
			},
			groupIndex: 0,
		},
	}
	init := buildInit(7, trackKID)
	moof, sampleData := buildFragment(t, 7, groupKID, samples)
	input := testConcat(init, moof, testBox("mdat", sampleData))

	parsed, err := Parse(input)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(parsed.Samples) != 2 {
		t.Fatalf("got %d samples, want 2", len(parsed.Samples))
	}
	if len(parsed.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", parsed.Warnings)
	}
	if len(parsed.KeyIDs) != 2 || parsed.KeyIDs[0] != trackKID || parsed.KeyIDs[1] != groupKID {
		t.Fatalf("unexpected key table: %v", parsed.KeyIDs)
	}

	first := parsed.Samples[0]
	if first.KeyIndex != 2 || first.Params.KID != groupKID {
		t.Fatalf("first sample key index %d/kid %s, want 2/%s", first.KeyIndex, first.Params.KID, groupKID)
	}
	if first.ClearBytes != 9 || first.ProtectedBytes != 71 || first.TrailingClear != 0 {
		t.Fatalf("first sample ranges: clear=%d protected=%d trailing=%d",
			first.ClearBytes, first.ProtectedBytes, first.TrailingClear)
	}
	wantIntervals := []struct {
		kind   IntervalKind
		offset int64
		length int64
	}{
		{IntervalClear, 0, 5},
		{IntervalProtected, 5, 31},
		{IntervalClear, 36, 4},
		{IntervalProtected, 40, 40},
	}
	if len(first.Intervals) != len(wantIntervals) {
		t.Fatalf("got %d intervals, want %d", len(first.Intervals), len(wantIntervals))
	}
	for i, want := range wantIntervals {
		got := first.Intervals[i]
		if got.Kind != want.kind || got.SampleOffset != want.offset || got.Length != want.length {
			t.Errorf("interval %d = %+v, want %+v", i, got, want)
		}
	}
	if parsed.Samples[1].KeyIndex != 1 || parsed.Samples[1].Params.KID != trackKID {
		t.Fatalf("second sample did not fall back to the tenc key")
	}

	keyRing, err := NewKeyRing(
		Key{KID: trackKID, Key: keyA},
		Key{KID: groupKID, Key: keyB},
	)
	if err != nil {
		t.Fatal(err)
	}
	output, err := Decrypt(input, keyRing)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	for i, sample := range samples {
		parsedSample := parsed.Samples[i]
		got := output[parsedSample.DataOffset : parsedSample.DataOffset+int64(parsedSample.Size)]
		if !bytes.Equal(got, sample.plain) {
			t.Errorf("sample %d plaintext mismatch", i+1)
		}
	}
	if !bytes.Equal(input[:len(init)+len(moof)], output[:len(init)+len(moof)]) {
		t.Error("decryption modified moov/moof bytes")
	}
}

func TestMissingLocalKeyReportsKeyIndex(t *testing.T) {
	keyA, keyB := randomBytes(t, 16), randomBytes(t, 16)
	kidA, kidB := randomBytes(t, 16), randomBytes(t, 16)
	var trackKID, groupKID KeyID
	copy(trackKID[:], kidA)
	copy(groupKID[:], kidB)
	samples := []fixtureSample{{
		plain: randomBytes(t, 32), key: keyB, iv: randomBytes(t, 16),
		subsamples: []Subsample{{ClearBytes: 4, ProtectedBytes: 28}},
		groupIndex: 1,
	}}
	input := testConcat(
		buildInit(9, trackKID),
		func() []byte {
			moof, data := buildFragment(t, 9, groupKID, samples)
			return testConcat(moof, testBox("mdat", data))
		}(),
	)
	keyRing, err := NewKeyRing(Key{KID: trackKID, Key: keyA})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Decrypt(input, keyRing)
	if err == nil || !strings.Contains(err.Error(), "key index 2") {
		t.Fatalf("got error %v, want key index 2", err)
	}
}

func TestNonFragmentedSaizSaioFallback(t *testing.T) {
	key := randomBytes(t, 16)
	kidBytes := randomBytes(t, 16)
	var kid KeyID
	copy(kid[:], kidBytes)
	samples := []fixtureSample{
		{
			plain: randomBytes(t, 64), key: key, iv: randomBytes(t, 16),
			subsamples: []Subsample{{ClearBytes: 6, ProtectedBytes: 58}},
		},
		{
			plain: randomBytes(t, 72), key: key, iv: randomBytes(t, 16),
			subsamples: []Subsample{
				{ClearBytes: 4, ProtectedBytes: 28},
				{ClearBytes: 5, ProtectedBytes: 35},
			},
		},
	}
	var sampleData, auxData, stszEntries []byte
	var saizSizes []byte
	for _, sample := range samples {
		sampleData = append(sampleData, encryptCENC(t, sample.plain, sample.key, sample.iv, sample.subsamples)...)
		entry := testConcat(sample.iv, testU16(uint16(len(sample.subsamples))))
		for _, subsample := range sample.subsamples {
			entry = testConcat(entry, testU16(subsample.ClearBytes), testU32(subsample.ProtectedBytes))
		}
		auxData = append(auxData, entry...)
		stszEntries = testConcat(stszEntries, testU32(uint32(len(sample.plain))))
		saizSizes = append(saizSizes, byte(len(entry)))
	}
	stsz := testFullBox("stsz", 0, 0, testConcat(testU32(0), testU32(uint32(len(samples))), stszEntries))
	stsc := testFullBox("stsc", 0, 0, testConcat(
		testU32(1), testU32(1), testU32(uint32(len(samples))), testU32(1),
	))
	stco := testFullBox("stco", 0, 0, testConcat(testU32(1), testU32(0)))
	saiz := testFullBox("saiz", 0, 0, testConcat(
		[]byte{0}, testU32(uint32(len(samples))), saizSizes,
	))
	saio := testFullBox("saio", 0, 0, testConcat(testU32(1), testU32(0)))
	init := buildInitWithStbl(11, kid, testConcat(stsz, stsc, stco, saiz, saio))
	mdat := testBox("mdat", sampleData)
	auxBox := testBox("free", auxData)

	stcoType := bytes.Index(init, []byte("stco"))
	binary.BigEndian.PutUint32(init[stcoType-4+16:], uint32(len(init)+8))
	saioType := bytes.Index(init, []byte("saio"))
	binary.BigEndian.PutUint32(init[saioType-4+16:], uint32(len(init)+len(mdat)+8))
	input := testConcat(init, mdat, auxBox)

	file, err := Parse(input)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(file.Samples) != 2 || len(file.Fragments) != 0 {
		t.Fatalf("got %d samples and %d fragments", len(file.Samples), len(file.Fragments))
	}
	if len(file.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", file.Warnings)
	}
	keyRing, err := NewKeyRing(Key{KID: kid, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	output, err := Decrypt(input, keyRing)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	for i, sample := range samples {
		parsed := file.Samples[i]
		got := output[parsed.DataOffset : parsed.DataOffset+int64(parsed.Size)]
		if !bytes.Equal(got, sample.plain) {
			t.Errorf("sample %d plaintext mismatch", i+1)
		}
	}
}
