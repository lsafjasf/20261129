package fmp4

import (
	"bytes"
	"math"
	"math/rand"
	"testing"
)

func TestValidateAcceptsGeneratedFragmentChain(t *testing.T) {
	r := rand.New(rand.NewSource(41))
	initData := testInit()
	var chain []byte
	var base uint64
	for i := 0; i < 5; i++ {
		frag := generateFragment(t, r, uint32(100+i), 7, base, 1+r.Intn(8), 64)
		chain = append(chain, frag.bytes...)
		base += sumDurations(frag.durations)
	}
	data := concat(initData, chain)

	prefix, err := Validate(data)
	if err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if !bytes.Equal(prefix, data) {
		t.Fatal("valid input was not returned unchanged")
	}
	result := Inspect(data)
	if result.Issue != nil {
		t.Fatalf("Inspect returned issue: %v", result.Issue)
	}
	if len(result.Fragments) != 5 {
		t.Fatalf("got %d fragments, want 5", len(result.Fragments))
	}
	if result.LastSequenceNumber != 104 {
		t.Fatalf("last sequence = %d, want 104", result.LastSequenceNumber)
	}
}

func TestValidateKeepsPrefixAtDuplicateSequence(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	initData := testInit()
	base := uint64(0)
	var good []byte
	var last generatedFragment
	for i := 0; i < 3; i++ {
		last = generateFragment(t, r, uint32(10+i), 1, base, 4, 80)
		good = append(good, last.bytes...)
		base += sumDurations(last.durations)
	}
	duplicate := generateFragment(t, r, 12, 1, base, 4, 80)
	next := generateFragment(t, r, 13, 1, base+sumDurations(duplicate.durations), 4, 80)
	data := concat(initData, good, duplicate.bytes, next.bytes)

	prefix, err := Validate(data)
	if err != nil {
		ve, ok := err.(*ValidationError)
		if !ok || ve.Kind != ErrSequenceNumber {
			t.Fatalf("got %v, want sequence-number error", err)
		}
	} else {
		t.Fatal("duplicate sequence was accepted")
	}
	want := concat(initData, good)
	if !bytes.Equal(prefix, want) {
		t.Fatalf("prefix ends at %d, want %d; validator resynchronized", len(prefix), len(want))
	}
}

func TestValidateRejectsBaseDecodeTimeOverlap(t *testing.T) {
	r := rand.New(rand.NewSource(43))
	initData := testInit()
	first := generateFragment(t, r, 20, 1, 500, 5, 64)
	badBase := uint64(500)
	bad := generateFragment(t, r, 21, 1, badBase, 5, 64)
	data := concat(initData, first.bytes, bad.bytes)

	prefix, err := Validate(data)
	if err == nil {
		t.Fatal("overlapping base decode time was accepted")
	}
	ve := err.(*ValidationError)
	if ve.Kind != ErrBaseDecodeTime || ve.TrackID != 1 {
		t.Fatalf("got %v, want base-decode-time error", ve)
	}
	want := concat(initData, first.bytes)
	if !bytes.Equal(prefix, want) {
		t.Fatalf("prefix ends at %d, want %d", len(prefix), len(want))
	}
}

func TestValidateRejectsSampleSizeMismatch(t *testing.T) {
	tests := []struct {
		name      string
		declared  uint32
		available int
	}{
		{name: "declared larger than mdat", declared: 100, available: 50},
		{name: "declared smaller than mdat", declared: 50, available: 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := rand.New(rand.NewSource(44))
			initData := testInit()
			first := generateFragment(t, r, 30, 1, 0, 3, 64)
			bad := makeFragment(31, 1, sumDurations(first.durations),
				[]uint32{tc.declared}, []uint32{10}, randomBytes(t, r, tc.available))
			data := concat(initData, first.bytes, bad)

			prefix, err := Validate(data)
			if err == nil {
				t.Fatal("sample-size mismatch was accepted")
			}
			if err.(*ValidationError).Kind != ErrSampleSize {
				t.Fatalf("got %v, want sample-size error", err)
			}
			want := concat(initData, first.bytes)
			if !bytes.Equal(prefix, want) {
				t.Fatalf("prefix ends at %d, want %d", len(prefix), len(want))
			}
		})
	}
}

func TestValidateRejectsHalfMDATAndKeepsPrefix(t *testing.T) {
	r := rand.New(rand.NewSource(45))
	initData := testInit()
	first := generateFragment(t, r, 40, 1, 0, 4, 64)
	second := generateFragment(t, r, 41, 1, sumDurations(first.durations), 4, 64)
	good := concat(initData, first.bytes, second.bytes)

	moofLen := len(makeMoof(42, 1, sumDurations(first.durations)+sumDurations(second.durations),
		thirdSizes(t), thirdDurations()))
	third := makeFragment(42, 1, sumDurations(first.durations)+sumDurations(second.durations),
		thirdSizes(t), thirdDurations(), randomBytes(t, r, 32))
	half := third[:moofLen+boxHeaderSize+16]
	data := concat(good, half)

	prefix, err := Validate(data)
	if err == nil {
		t.Fatal("half-written mdat was accepted")
	}
	ve := err.(*ValidationError)
	if ve.Kind != ErrTruncatedMDAT {
		t.Fatalf("got %v, want truncated-mdat error", ve)
	}
	if !bytes.Equal(prefix, good) {
		t.Fatalf("prefix ends at %d, want %d", len(prefix), len(good))
	}
}

func thirdSizes(t *testing.T) []uint32 {
	t.Helper()
	return []uint32{8, 8, 8, 8}
}

func thirdDurations() []uint32 {
	return []uint32{10, 10, 10, 10}
}

func TestValidateKeepsCompleteFragmentBeforeTruncatedBoxHeader(t *testing.T) {
	r := rand.New(rand.NewSource(46))
	initData := testInit()
	frag := generateFragment(t, r, 50, 1, 0, 3, 64)
	complete := concat(initData, frag.bytes)
	data := append(append([]byte(nil), complete...), 0x00, 0x00, 0x01)

	prefix, err := Validate(data)
	if err == nil {
		t.Fatal("truncated trailing box header was accepted")
	}
	if err.(*ValidationError).Kind != ErrTruncatedBox {
		t.Fatalf("got %v, want truncated-box error", err)
	}
	if !bytes.Equal(prefix, complete) {
		t.Fatalf("prefix ends at %d, want %d", len(prefix), len(complete))
	}
}

func TestValidateRejectsMoofEmbeddedInMDAT(t *testing.T) {
	r := rand.New(rand.NewSource(47))
	initData := testInit()
	first := generateFragment(t, r, 60, 1, 0, 3, 64)
	residual := makeMoof(61, 1, sumDurations(first.durations),
		[]uint32{1, 1, 1}, []uint32{10, 10, 10})
	total := len(residual) + 64
	payload := concat(residual, randomBytes(t, r, total-len(residual)))
	bad := makeFragment(61, 1, sumDurations(first.durations),
		[]uint32{uint32(total)}, []uint32{10}, payload)
	data := concat(initData, first.bytes, bad)

	prefix, err := Validate(data)
	if err == nil {
		t.Fatal("moof embedded in mdat was accepted")
	}
	if err.(*ValidationError).Kind != ErrEmbeddedFragment {
		t.Fatalf("got %v, want embedded-fragment error", err)
	}
	want := concat(initData, first.bytes)
	if !bytes.Equal(prefix, want) {
		t.Fatalf("prefix ends at %d, want %d", len(prefix), len(want))
	}
}

func TestValidateAcceptsSequenceWrap(t *testing.T) {
	r := rand.New(rand.NewSource(48))
	initData := testInit()
	base := uint64(0)
	var chain []byte
	for _, seq := range []uint32{math.MaxUint32, 0, 1} {
		frag := generateFragment(t, r, seq, 1, base, 2, 64)
		chain = append(chain, frag.bytes...)
		base += sumDurations(frag.durations)
	}
	data := concat(initData, chain)
	prefix, err := Validate(data)
	if err != nil {
		t.Fatalf("sequence wrap rejected: %v", err)
	}
	if !bytes.Equal(prefix, data) {
		t.Fatal("valid wrapped sequence was changed")
	}
}

func TestValidateTruncationMatrixKeepsOnlyCompleteFragments(t *testing.T) {
	r := rand.New(rand.NewSource(49))
	initData := testInit()
	var chain []byte
	var boundaries []int
	base := uint64(0)
	for i := 0; i < 4; i++ {
		frag := generateFragment(t, r, uint32(70+i), 1, base, 3+i, 64)
		chain = append(chain, frag.bytes...)
		boundaries = append(boundaries, len(initData)+len(chain))
		base += sumDurations(frag.durations)
	}
	data := concat(initData, chain)

	for cut := len(initData); cut <= len(data); cut++ {
		wantEnd := len(initData)
		for _, end := range boundaries {
			if end <= cut {
				wantEnd = end
			}
		}
		prefix, err := Validate(data[:cut])
		if cut == wantEnd && err != nil {
			t.Fatalf("cut %d is a clean boundary but got %v", cut, err)
		}
		if cut != wantEnd && err == nil {
			t.Fatalf("cut %d inside a fragment was accepted", cut)
		}
		if !bytes.Equal(prefix, data[:wantEnd]) {
			t.Fatalf("cut %d: prefix end %d, want %d", cut, len(prefix), wantEnd)
		}
	}
}

func TestValidateUsesTFHDDefaultSampleFields(t *testing.T) {
	initData := testInit()
	payloadSize := uint32(20)
	sampleCount := uint32(4)
	makeDefaultFragment := func(seq uint32, base uint64) []byte {
		mfhd := fullBox("mfhd", 0, 0, be32(seq))
		tfhd := fullBox("tfhd", 0, tfhdDefaultSampleDuration|tfhdDefaultSampleSize,
			concat(be32(9), be32(10), be32(20)))
		tfdt := fullBox("tfdt", 0, 0, be32(uint32(base)))
		trun := fullBox("trun", 0, 0, be32(sampleCount))
		traf := makeBox("traf", concat(tfhd, tfdt, trun))
		moof := makeBox("moof", concat(mfhd, traf))
		return concat(moof, makeBox("mdat", make([]byte, sampleCount*payloadSize)))
	}
	data := concat(initData,
		makeDefaultFragment(80, 0),
		makeDefaultFragment(81, 40))

	prefix, err := Validate(data)
	if err != nil {
		t.Fatalf("default tfhd fields rejected: %v", err)
	}
	if !bytes.Equal(prefix, data) {
		t.Fatal("valid default sample fields were changed")
	}
	result := Inspect(data)
	if got := result.Fragments[0].SampleBytes; got != uint64(sampleCount*payloadSize) {
		t.Fatalf("sample bytes = %d, want %d", got, sampleCount*payloadSize)
	}
}

func TestValidateReportsMissingMDAT(t *testing.T) {
	r := rand.New(rand.NewSource(50))
	initData := testInit()
	first := generateFragment(t, r, 90, 1, 0, 3, 64)
	moofOnly := makeMoof(91, 1, sumDurations(first.durations),
		[]uint32{4, 4}, []uint32{10, 10})
	data := concat(initData, first.bytes, moofOnly)

	prefix, err := Validate(data)
	if err == nil {
		t.Fatal("moof without mdat was accepted")
	}
	if err.(*ValidationError).Kind != ErrMissingMDAT {
		t.Fatalf("got %v, want missing-mdat error", err)
	}
	want := concat(initData, first.bytes)
	if !bytes.Equal(prefix, want) {
		t.Fatalf("prefix ends at %d, want %d", len(prefix), len(want))
	}
}

func TestValidateAccepts64BitTFDT(t *testing.T) {
	r := rand.New(rand.NewSource(51))
	initData := testInit()
	base := uint64(1) << 40
	var chain []byte
	for i := 0; i < 3; i++ {
		frag := generateFragment(t, r, uint32(95+i), 1, base, 2, 64)
		chain = append(chain, frag.bytes...)
		base += sumDurations(frag.durations)
	}
	data := concat(initData, chain)
	prefix, err := Validate(data)
	if err != nil {
		t.Fatalf("64-bit tfdt rejected: %v", err)
	}
	if !bytes.Equal(prefix, data) {
		t.Fatal("valid 64-bit tfdt was changed")
	}
}
