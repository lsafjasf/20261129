package vvc

import (
	"encoding/binary"
	"testing"
)

type testBitWriter struct {
	bits []bool
}

func (w *testBitWriter) u(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		w.bits = append(w.bits, (v>>uint(i))&1 != 0)
	}
}

func (w *testBitWriter) flag(v bool) {
	if v {
		w.u(1, 1)
	} else {
		w.u(0, 1)
	}
}

func (w *testBitWriter) ue(v uint32) {
	code := v + 1
	n := 0
	for x := code; x > 1; x >>= 1 {
		n++
	}
	for i := 0; i < n; i++ {
		w.flag(false)
	}
	w.u(code, n+1)
}

func (w *testBitWriter) se(v int32) {
	if v > 0 {
		w.ue(uint32(2*v - 1))
	} else {
		w.ue(uint32(-2 * v))
	}
}

func (w *testBitWriter) bytes() []byte {
	out := make([]byte, (len(w.bits)+7)/8)
	for i, b := range w.bits {
		if b {
			out[i/8] |= 1 << uint(7-i%8)
		}
	}
	return out
}

type testSPS struct {
	id              uint8
	chroma          uint8
	alf             bool
	lmcs            bool
	explicitScaling bool
}

func buildTestSPS(opts testSPS) []byte {
	w := &testBitWriter{}
	w.u(uint32(opts.id), 4)
	w.u(0, 4)
	w.u(0, 3)
	w.u(uint32(opts.chroma), 2)
	w.u(0, 2)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.ue(64)
	w.ue(64)
	w.flag(false)
	w.flag(false)
	w.ue(0)
	w.flag(false)
	w.flag(false)
	w.u(0, 4)
	w.flag(false)
	w.u(0, 2)
	w.u(0, 2)
	w.ue(0)
	w.flag(false)
	w.ue(0)
	w.ue(0)
	if opts.chroma != 0 {
		w.flag(false)
	}
	w.ue(0)
	w.ue(0)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	if opts.chroma != 0 {
		w.flag(false)
		w.flag(true)
		w.se(0)
		w.ue(0)
		w.ue(0)
		w.ue(0)
	}
	w.flag(false)
	w.flag(opts.alf)
	if opts.alf && opts.chroma != 0 {
		w.flag(false)
	}
	w.flag(opts.lmcs)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.ue(0)
	w.ue(0)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.ue(0)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.ue(0)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	if opts.chroma != 0 {
		w.flag(false)
	}
	if opts.chroma == 1 {
		w.flag(false)
		w.flag(false)
	}
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(opts.explicitScaling)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	return w.bytes()
}

type testPPS struct {
	id          uint8
	spsID       uint8
	alfInPH     bool
	noPartition bool
}

func buildTestPPS(opts testPPS) []byte {
	w := &testBitWriter{}
	w.u(uint32(opts.id), 6)
	w.u(uint32(opts.spsID), 4)
	w.flag(false)
	w.ue(64)
	w.ue(64)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(opts.noPartition)
	w.flag(false)
	if !opts.noPartition {
		w.u(0, 2)
		w.ue(0)
		w.ue(0)
		w.ue(1)
		w.ue(1)
		w.flag(true)
		w.flag(false)
	}
	w.flag(false)
	w.ue(0)
	w.ue(0)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	w.se(0)
	w.flag(false)
	w.flag(false)
	w.flag(false)
	if !opts.noPartition {
		w.flag(false)
		w.flag(false)
		w.flag(opts.alfInPH)
		w.flag(false)
	}
	w.flag(false)
	w.flag(false)
	w.flag(false)
	return w.bytes()
}

type testPH struct {
	ppsID  uint8
	alfAPS []uint8
}

func buildTestPH(opts testPH) []byte {
	w := &testBitWriter{}
	w.flag(true)
	w.flag(true)
	w.flag(false)
	w.flag(false)
	w.ue(uint32(opts.ppsID))
	w.u(0, 4)
	if len(opts.alfAPS) > 0 {
		w.flag(true)
		w.u(uint32(len(opts.alfAPS)), 3)
		for _, id := range opts.alfAPS {
			w.u(uint32(id), 3)
		}
		w.flag(false)
		w.flag(false)
	}
	return w.bytes()
}

func buildTestSlice(embeddedPH *[]byte) []byte {
	w := &testBitWriter{}
	if embeddedPH != nil {
		w.flag(true)
		ph := newBitReader(*embeddedPH)
		for ph.pos < len(ph.data)*8 {
			b, err := ph.flag()
			if err != nil {
				break
			}
			w.flag(b)
		}
	} else {
		w.flag(false)
	}
	return w.bytes()
}

func testNAL(nalType NALType, rbsp []byte) []byte {
	header := []byte{0, byte(nalType<<3) | 1}
	return append(header, rbsp...)
}

func testAnnexB(nals ...[]byte) []byte {
	var out []byte
	for _, nal := range nals {
		out = append(out, 0, 0, 0, 1)
		out = append(out, nal...)
	}
	return out
}

func TestVVCNALTypeTable(t *testing.T) {
	cases := map[NALType]uint8{
		NALTrail: 0, NALIDRWRADL: 7, NALIDRNLP: 8, NALCRA: 9, NALGDR: 10,
		NalVPS: 14, NalSPS: 15, NalPPS: 16, NALPrefixAPS: 17,
		NALSuffixAPS: 18, NALPH: 19, NALAUD: 20,
	}
	for typ, want := range cases {
		if uint8(typ) != want {
			t.Fatalf("%s = %d, want %d", typ, typ, want)
		}
	}
}

func TestActivationIntervalsFollowPPSAndSPSSwitches(t *testing.T) {
	sps0 := buildTestSPS(testSPS{id: 0, chroma: 1})
	sps1 := buildTestSPS(testSPS{id: 1, chroma: 1})
	pps0 := buildTestPPS(testPPS{id: 0, spsID: 0, noPartition: true})
	pps1 := buildTestPPS(testPPS{id: 1, spsID: 1, noPartition: true})
	ph0 := buildTestPH(testPH{ppsID: 0})
	ph1 := buildTestPH(testPH{ppsID: 1})
	slice := buildTestSlice(nil)

	stream := testAnnexB(
		testNAL(NalSPS, sps0), testNAL(NalPPS, pps0), testNAL(NALPH, ph0), testNAL(NALTrail, slice),
		testNAL(NALPH, ph0), testNAL(NALTrail, slice),
		testNAL(NalSPS, sps1), testNAL(NalPPS, pps1), testNAL(NALPH, ph1), testNAL(NALTrail, slice),
		testNAL(NALPH, ph1), testNAL(NALTrail, slice),
		testNAL(NALPH, ph0), testNAL(NALTrail, slice),
	)
	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.AccessUnits) != 5 {
		t.Fatalf("got %d AUs, want 5", len(report.AccessUnits))
	}
	if len(report.Violations) != 0 {
		t.Fatalf("unexpected violations: %+v; params: %+v", report.Violations, report.ParamSets)
	}
	ppsIntervals := findIntervals(t, report, ParamKey{Kind: KindPPS, ID: 0})
	if got := formatIntervals(ppsIntervals); got != "[0,2),[4,5)" {
		t.Fatalf("PPS#0 intervals = %s", got)
	}
	spsIntervals := findIntervals(t, report, ParamKey{Kind: KindSPS, ID: 1})
	if got := formatIntervals(spsIntervals); got != "[2,4)" {
		t.Fatalf("SPS#1 intervals = %s", got)
	}
}

func TestFutureAPSIsReported(t *testing.T) {
	sps := buildTestSPS(testSPS{id: 0, chroma: 1, alf: true})
	pps := buildTestPPS(testPPS{id: 0, spsID: 0, alfInPH: true})
	ph := buildTestPH(testPH{ppsID: 0, alfAPS: []uint8{1}})
	aps := &testBitWriter{}
	aps.u(0, 3)
	aps.u(1, 5)
	slice := buildTestSlice(nil)
	stream := testAnnexB(
		testNAL(NalSPS, sps), testNAL(NalPPS, pps), testNAL(NALPH, ph), testNAL(NALTrail, slice),
		testNAL(NALPrefixAPS, aps.bytes()), testNAL(NALPH, ph), testNAL(NALTrail, slice),
	)
	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Violations) != 1 || report.Violations[0].Code != "future_parameter_set" {
		t.Fatalf("violations = %+v", report.Violations)
	}
	if !report.AccessUnits[0].Early {
		t.Fatal("AU 0 should be marked before activation")
	}
	key := ParamKey{Kind: KindAPS, ID: 1, APSType: APSALF}
	if got := formatIntervals(findIntervals(t, report, key)); got != "[1,2)" {
		t.Fatalf("APS intervals = %s", got)
	}
}

func TestFuturePPSMarksEarlyAccessUnit(t *testing.T) {
	sps0 := buildTestSPS(testSPS{id: 0, chroma: 1})
	sps1 := buildTestSPS(testSPS{id: 1, chroma: 1})
	pps0 := buildTestPPS(testPPS{id: 0, spsID: 0, noPartition: true})
	pps1 := buildTestPPS(testPPS{id: 1, spsID: 1, noPartition: true})
	ph0 := buildTestPH(testPH{ppsID: 0})
	ph1 := buildTestPH(testPH{ppsID: 1})
	slice := buildTestSlice(nil)
	aud := []byte{0x80}

	stream := testAnnexB(
		testNAL(NalSPS, sps0), testNAL(NalPPS, pps0), testNAL(NALPH, ph0), testNAL(NALTrail, slice),
		testNAL(NALPH, ph1),
		testNAL(NALAUD, aud),
		testNAL(NalSPS, sps1), testNAL(NalPPS, pps1), testNAL(NALPH, ph1), testNAL(NALTrail, slice),
	)
	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.AccessUnits) != 3 {
		t.Fatalf("got %d AUs, want 3", len(report.AccessUnits))
	}
	if !report.AccessUnits[1].Early {
		t.Fatal("AU 1 should be before PPS activation")
	}
	found := false
	for _, v := range report.Violations {
		if v.Code == "future_parameter_set" && v.Param.Kind == KindPPS && v.Param.ID == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("future PPS violation not found: %+v", report.Violations)
	}
	if got := formatIntervals(findIntervals(t, report, ParamKey{Kind: KindPPS, ID: 1})); got != "[2,3)" {
		t.Fatalf("PPS#1 intervals = %s", got)
	}
}

func TestLengthPrefixedAndEmbeddedPH(t *testing.T) {
	sps := buildTestSPS(testSPS{id: 0, chroma: 1})
	pps := buildTestPPS(testPPS{id: 0, spsID: 0, noPartition: true})
	ph := buildTestPH(testPH{ppsID: 0})
	slice := buildTestSlice(&ph)
	nals := [][]byte{
		testNAL(NalSPS, sps),
		testNAL(NalPPS, pps),
		testNAL(NALTrail, slice),
	}
	var stream []byte
	for _, nal := range nals {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(nal)))
		stream = append(stream, size[:]...)
		stream = append(stream, nal...)
	}
	report, err := AnalyzeWithOptions(stream, Options{Format: FormatLengthPrefixed})
	if err != nil {
		t.Fatal(err)
	}
	if report.Format != string(FormatLengthPrefixed) {
		t.Fatalf("format = %q", report.Format)
	}
	if len(report.AccessUnits) != 1 || len(report.Violations) != 0 {
		t.Fatalf("AUs=%d violations=%+v", len(report.AccessUnits), report.Violations)
	}
	if len(report.References) == 0 || report.References[0].To.Kind != KindPPS {
		t.Fatalf("unexpected references: %+v", report.References)
	}
}

func findIntervals(t *testing.T, report *Report, key ParamKey) []Interval {
	t.Helper()
	for _, ps := range report.ParamSets {
		if ps.Key == key {
			return ps.Intervals
		}
	}
	t.Fatalf("parameter set %s not found", key)
	return nil
}

func formatIntervals(in []Interval) string {
	var out string
	for i, v := range in {
		if i > 0 {
			out += ","
		}
		out += "[" + itoa(v.StartAU) + "," + itoa(v.EndAU) + ")"
	}
	return out
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
