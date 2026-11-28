package main

import (
	"os"
	"path/filepath"
	"testing"

	"mcts/hevc"
	"mcts/internal/testhevc"
)

func TestExtractCommandWritesVerifiedStream(t *testing.T) {
	orig := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	replacement := testhevc.Params{Width: 64, Height: 64}
	input := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(orig)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(orig)),
		testhevc.SEI(hevc.SEITemporalMCTS, testhevc.MCTSTileSet(0)),
		testhevc.SEI(hevc.SEIMCTSExtractionInfoSets,
			testhevc.ExtractionInfo([]byte{0x80}, testhevc.SPS(replacement), testhevc.PPS(replacement))),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 1, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 2, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	dir := t.TempDir()
	inPath := filepath.Join(dir, "full.hevc")
	outPath := filepath.Join(dir, "tile.hevc")
	if err := os.WriteFile(inPath, input, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runExtract([]string{"--mcts-id", "7", "-o", outPath, inPath}); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := hevc.ParseStream(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(stream.Pictures) != 1 || len(stream.Pictures[0].Slices) != 1 {
		t.Fatalf("unexpected extracted structure: pictures=%d", len(stream.Pictures))
	}
	if stream.Pictures[0].Slices[0].Header.Address != 0 {
		t.Fatal("extracted slice address is not zero")
	}
}
