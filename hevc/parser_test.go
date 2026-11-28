package hevc_test

import (
	"bytes"
	"testing"

	"mcts/hevc"
	"mcts/internal/testhevc"
)

func TestParseSPSPPSAndTileMapping(t *testing.T) {
	params := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	sps, err := hevc.ParseSPS(testhevc.SPS(params))
	if err != nil {
		t.Fatal(err)
	}
	pps, err := hevc.ParsePPS(testhevc.PPS(params), sps)
	if err != nil {
		t.Fatal(err)
	}
	if sps.PicWidthInCtbsY != 2 || sps.PicHeightInCtbsY != 2 {
		t.Fatalf("CTB grid = %dx%d", sps.PicWidthInCtbsY, sps.PicHeightInCtbsY)
	}
	if got := pps.ColumnWidth; !bytes.Equal(toBytes(got), []byte{1, 1}) {
		t.Fatalf("column widths = %v", got)
	}
	grid, err := hevc.NewTileGrid(sps, pps)
	if err != nil {
		t.Fatal(err)
	}
	for rs, want := range []uint32{0, 1, 2, 3} {
		tile, err := grid.TileAtCTB(uint32(rs))
		if err != nil {
			t.Fatal(err)
		}
		if tile.Index != want {
			t.Fatalf("CTB %d tile = %d, want %d", rs, tile.Index, want)
		}
	}
}

func TestParseStreamSliceAddresses(t *testing.T) {
	params := testhevc.Params{Width: 128, Height: 128, TileCols: 2, TileRows: 2, Uniform: true}
	data := testhevc.Stream(
		testhevc.NAL(hevc.NALSPS, testhevc.SPS(params)),
		testhevc.NAL(hevc.NALPPS, testhevc.PPS(params)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(true, 0, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 1, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 2, 4)),
		testhevc.NAL(hevc.NALIDRNLP, testhevc.Slice(false, 3, 4)),
	)
	stream, err := hevc.ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(stream.Pictures) != 1 || len(stream.Pictures[0].Slices) != 4 {
		t.Fatalf("pictures=%d slices=%d", len(stream.Pictures), len(stream.Pictures[0].Slices))
	}
	for i, si := range stream.Pictures[0].Slices {
		if si.Header.Address != uint32(i) {
			t.Fatalf("slice %d address = %d", i, si.Header.Address)
		}
		if si.TileID != uint32(i) {
			t.Fatalf("slice %d tile = %d", i, si.TileID)
		}
	}
}

func TestEmulationPreventionRoundTrip(t *testing.T) {
	src := []byte{0x00, 0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x00, 0x00, 0x03}
	escaped := hevc.AddEmulationPrevention(src)
	got := hevc.RemoveEmulationPrevention(escaped)
	if !bytes.Equal(got, src) {
		t.Fatalf("round trip = %x, want %x", got, src)
	}
}

func toBytes(v []uint32) []byte {
	out := make([]byte, len(v))
	for i := range v {
		out[i] = byte(v[i])
	}
	return out
}
