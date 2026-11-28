package audit_test

import (
	"testing"

	"mcts/audit"
	"mcts/hevc"
	"mcts/internal/testhevc"
)

func TestAuditAndExtractSingleTile(t *testing.T) {
	orig := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	replacement := testhevc.Params{Width: 64, Height: 64}
	vps := []byte{0x80}
	sps := testhevc.SPS(replacement)
	pps := testhevc.PPS(replacement)
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(orig)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(orig)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileSet(0)),
		testhevc.SEI(hevc.SEIMCTSExtractionInfoSets, testhevc.ExtractionInfo(vps, sps, pps)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 1, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 2, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	report, err := audit.Analyze(stream, audit.Options{
		RequireMCTS: true, RequireStartIRAP: true, CheckExtractReady: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors != 0 {
		t.Fatalf("unexpected audit errors:\n%s", audit.FormatFindings(report.Findings))
	}
	if !report.ExtractionReady {
		t.Fatal("extraction should be ready")
	}
	target, err := audit.FindTarget(stream, audit.Options{MCTSID: uint32Ptr(7)})
	if err != nil {
		t.Fatal(err)
	}
	out, err := audit.Extract(stream, target, audit.ExtractOptions{})
	if err != nil {
		t.Fatal(err)
	}
	extracted, err := hevc.ParseStream(out)
	if err != nil {
		t.Fatal(err)
	}
	post, err := audit.Analyze(extracted, audit.Options{RequireStartIRAP: true})
	if err != nil {
		t.Fatal(err)
	}
	if post.Errors != 0 {
		t.Fatalf("extracted stream errors:\n%s", audit.FormatFindings(post.Findings))
	}
	if got := extracted.SPS[0].CroppedWidth(); got != 64 {
		t.Fatalf("extracted width = %d", got)
	}
	if len(extracted.Pictures) != 1 || len(extracted.Pictures[0].Slices) != 1 {
		t.Fatalf("extracted pictures=%d", len(extracted.Pictures))
	}
	if !extracted.Pictures[0].Slices[0].Header.FirstSegment {
		t.Fatal("extracted slice is not marked first")
	}
}

func TestAuditDetectsMixedSlice(t *testing.T) {
	params := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(params)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(params)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileSet(0)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	report, err := audit.Analyze(stream, audit.Options{RequireMCTS: true, RequireStartIRAP: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors == 0 {
		t.Fatal("mixed slice was not rejected")
	}
	found := false
	for _, f := range report.Findings {
		if f.Code == "SLICE_CROSSES_MCTS" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing SLICE_CROSSES_MCTS:\n%s", audit.FormatFindings(report.Findings))
	}
}

func TestExtractRewritesSecondSliceAddress(t *testing.T) {
	orig := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	replacement := testhevc.Params{Width: 128, Height: 64, TileCols: 2, TileRows: 1, Uniform: true}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(orig)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(orig)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileRect(0, 1)),
		testhevc.SEI(hevc.SEIMCTSExtractionInfoSets,
			testhevc.ExtractionInfo([]byte{0x80}, testhevc.SPS(replacement), testhevc.PPS(replacement))),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 1, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 2, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	target, err := audit.FindTarget(stream, audit.Options{MCTSID: uint32Ptr(7)})
	if err != nil {
		t.Fatal(err)
	}
	out, err := audit.Extract(stream, target, audit.ExtractOptions{})
	if err != nil {
		t.Fatal(err)
	}
	extracted, err := hevc.ParseStream(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(extracted.Pictures) != 1 || len(extracted.Pictures[0].Slices) != 2 {
		t.Fatalf("extracted pictures=%d", len(extracted.Pictures))
	}
	first := extracted.Pictures[0].Slices[0].Header
	second := extracted.Pictures[0].Slices[1].Header
	if !first.FirstSegment || second.FirstSegment {
		t.Fatalf("first flags = %t/%t", first.FirstSegment, second.FirstSegment)
	}
	if second.Address != 1 || second.AddressBits != 1 {
		t.Fatalf("second address = %d with %d bits, want 1 with 1 bit",
			second.Address, second.AddressBits)
	}
}

func TestExtractRefusesMixedSlice(t *testing.T) {
	params := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	replacement := testhevc.Params{Width: 64, Height: 64}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(params)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(params)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileSet(0)),
		testhevc.SEI(hevc.SEIMCTSExtractionInfoSets,
			testhevc.ExtractionInfo([]byte{0x80}, testhevc.SPS(replacement), testhevc.PPS(replacement))),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	target, err := audit.FindTarget(stream, audit.Options{MCTSID: uint32Ptr(7)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := audit.Extract(stream, target, audit.ExtractOptions{}); err == nil {
		t.Fatal("Extract accepted a mixed slice")
	}
}

func TestAuditWarnsOnCrossTileLoopFilter(t *testing.T) {
	params := testhevc.Params{
		Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true, LoopAcross: true,
	}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(params)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(params)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileSet(0)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 1, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 2, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	report, err := audit.Analyze(stream, audit.Options{RequireMCTS: true, RequireStartIRAP: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range report.Findings {
		if f.Code == "MCTS_FILTER_ACROSS_TILES" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing boundary-filter warning:\n%s", audit.FormatFindings(report.Findings))
	}
}

func TestExtractReadyRequiresReplacementSets(t *testing.T) {
	params := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(params)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(params)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileSet(0)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 1, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 2, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	report, err := audit.Analyze(stream, audit.Options{
		RequireMCTS: true, RequireStartIRAP: true, CheckExtractReady: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors == 0 || report.ExtractionReady {
		t.Fatalf("missing replacement sets should fail extract readiness:\n%s",
			audit.FormatFindings(report.Findings))
	}
}

func TestResyncRejectsRASLAfterOpenGOP(t *testing.T) {
	params := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(params)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(params)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileRect(0, 3)),
		testhevc.NAL(hevc.NALCRA, testhevc.SliceForType(true, 0, 4, hevc.NALCRA, 0)),
		testhevc.NAL(hevc.NALRASLN, testhevc.SliceForType(true, 0, 4, hevc.NALRASLN, 1)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	report, err := audit.Analyze(stream, audit.Options{RequireMCTS: true, RequireStartIRAP: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range report.Findings {
		if f.Code == "RESYNC_RASL" && f.Severity == audit.SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing RESYNC_RASL error:\n%s", audit.FormatFindings(report.Findings))
	}
}

func uint32Ptr(v uint32) *uint32 { return &v }
