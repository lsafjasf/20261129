package hevcau

import (
	"strings"
	"testing"
)

func TestSPSDerivesCTBAddressWidth(t *testing.T) {
	spsRaw := makeSPS(512, 512, 6)
	sps, err := parseSPS(spsRaw)
	if err != nil {
		t.Fatalf("parseSPS: %v", err)
	}
	if sps.Width != 512 || sps.Height != 512 {
		t.Fatalf("dimensions = %dx%d, want 512x512", sps.Width, sps.Height)
	}
	if sps.CTBSize != 64 || sps.PicSizeInCtbsY != 64 {
		t.Fatalf("CTB size/picture size = %d/%d, want 64/64", sps.CTBSize, sps.PicSizeInCtbsY)
	}
	if got := ceilLog2(int(sps.PicSizeInCtbsY)); got != 6 {
		t.Fatalf("address width = %d, want 6", got)
	}
}

func TestRebuildSwappedDependentSliceSegments(t *testing.T) {
	nals := [][]byte{
		nalWithHeader(nalTypeAUD, []byte{0x10}),
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, true, false, 0, 6),
		makeSlice(1, 0, false, true, 32, 6),
		makeSlice(1, 0, false, true, 16, 6),
	}
	stream := mustAnalyze(t, annexB(nals...))
	if len(stream.AUs) != 1 {
		t.Fatalf("access units = %d, want 1", len(stream.AUs))
	}
	au := stream.AUs[0]
	if !au.Changed {
		t.Fatal("access unit was not reordered")
	}

	want := []int{0, 1, 2, 3, 5, 4}
	for i, n := range au.Ordered {
		if n.Index != want[i] {
			t.Fatalf("ordered NAL %d = #%d, want #%d", i, n.Index, want[i])
		}
	}
	if len(au.BeforeIssues) == 0 {
		t.Fatal("expected a before-order dependency error")
	}
	if len(au.AfterIssues) != 0 {
		t.Fatalf("after-order issues = %v, want none", au.AfterIssues)
	}
}

func TestOutputRoundTripsToValidOrder(t *testing.T) {
	nals := [][]byte{
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, true, false, 0, 6),
		makeSlice(1, 0, false, true, 48, 6),
		makeSlice(1, 0, false, false, 32, 6),
		makeSlice(1, 0, false, true, 16, 6),
	}
	stream := mustAnalyze(t, annexB(nals...))
	out, err := stream.BytesAfter()
	if err != nil {
		t.Fatalf("BytesAfter: %v", err)
	}
	reparsed := mustAnalyze(t, out)
	if len(reparsed.AfterIssues()) != 0 {
		t.Fatalf("reparsed unresolved issues: %v", reparsed.AfterIssues())
	}
	if reparsed.AUs[0].Changed {
		t.Fatal("reparsed rebuilt stream still needs reordering")
	}
}

func TestDependentPPPMismatchIsReported(t *testing.T) {
	nals := [][]byte{
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makePPS(1, 0, true),
		makeSlice(1, 0, true, false, 0, 6),
		makeSlice(1, 1, false, true, 16, 6),
	}
	stream := mustAnalyze(t, annexB(nals...))
	issues := stream.AfterIssues()
	if len(issues) != 1 || issues[0].Kind != "dependent-pps-mismatch" {
		t.Fatalf("issues = %v, want one dependent-pps-mismatch", issues)
	}
}

func TestDependentWithoutIndependentIsReported(t *testing.T) {
	nals := [][]byte{
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, false, true, 16, 6),
		makeSlice(1, 0, false, true, 32, 6),
	}
	stream := mustAnalyze(t, annexB(nals...))
	found := false
	for _, issue := range stream.AfterIssues() {
		if issue.Kind == "dependent-without-independent" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %v, want dependent-without-independent", stream.AfterIssues())
	}
}

func TestDuplicateAndOutOfRangeAddressesAreReported(t *testing.T) {
	nals := [][]byte{
		makeSPS(192, 64, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, true, false, 0, 2),
		makeSlice(1, 0, false, false, 1, 2),
		makeSlice(1, 0, false, true, 1, 2),
		makeSlice(1, 0, false, false, 3, 2),
	}
	stream := mustAnalyze(t, annexB(nals...))
	kinds := map[string]bool{}
	for _, issue := range stream.AfterIssues() {
		kinds[issue.Kind] = true
	}
	if !kinds["duplicate-address"] || !kinds["address-out-of-range"] {
		t.Fatalf("issues = %v, want duplicate-address and address-out-of-range", stream.AfterIssues())
	}
}

func TestLengthPrefixedInputIsPreserved(t *testing.T) {
	nals := [][]byte{
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, true, false, 0, 6),
		makeSlice(1, 0, false, true, 32, 6),
		makeSlice(1, 0, false, true, 16, 6),
	}
	data := lengthPrefixed(4, nals...)
	stream := mustAnalyze(t, data)
	if stream.Framing != FramingLength || stream.LengthSize != 4 {
		t.Fatalf("framing = %v/%d, want length/4", stream.Framing, stream.LengthSize)
	}
	out, err := stream.BytesAfter()
	if err != nil {
		t.Fatalf("BytesAfter: %v", err)
	}
	if len(out) != len(data) {
		t.Fatalf("length-prefixed output size = %d, want %d", len(out), len(data))
	}
	reparsed := mustAnalyze(t, out)
	if reparsed.AUs[0].Changed || len(reparsed.AfterIssues()) != 0 {
		t.Fatalf("reparsed length-prefixed output still has issues: %v", reparsed.AfterIssues())
	}
}

func TestAnnexBAllowsLeadingZeroBytes(t *testing.T) {
	nals := [][]byte{
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, true, false, 0, 6),
	}
	data := append([]byte{0, 0}, annexB(nals...)...)
	stream := mustAnalyze(t, data)
	if stream.Framing != FramingAnnexB || len(stream.NALs) != len(nals) {
		t.Fatalf("framing/NALs = %v/%d, want Annex B/%d", stream.Framing, len(stream.NALs), len(nals))
	}
}

func TestReportShowsBothOrders(t *testing.T) {
	nals := [][]byte{
		makeSPS(512, 512, 6),
		makePPS(0, 0, true),
		makeSlice(1, 0, true, false, 0, 6),
		makeSlice(1, 0, false, true, 32, 6),
		makeSlice(1, 0, false, true, 16, 6),
	}
	report := FormatReport(mustAnalyze(t, annexB(nals...)))
	for _, want := range []string{"  before:", "  after :", "addr=32 dep", "addr=16 dep", "reordered: yes"} {
		if !strings.Contains(report, want) {
			t.Fatalf("report does not contain %q:\n%s", want, report)
		}
	}
}
