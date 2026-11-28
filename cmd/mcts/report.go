package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"mcts/audit"
	"mcts/hevc"
)

type spsView struct {
	ID          uint32 `json:"id"`
	Size        string `json:"size"`
	CropSize    string `json:"crop_size"`
	CTBLog2Size int    `json:"ctb_log2_size"`
	CTBGrid     string `json:"ctb_grid"`
	BitDepth    int    `json:"bit_depth_luma"`
}

type ppsView struct {
	ID              uint32 `json:"id"`
	SPSID           uint32 `json:"sps_id"`
	TilesEnabled    bool   `json:"tiles_enabled"`
	TileGrid        string `json:"tile_grid"`
	LoopAcrossTiles bool   `json:"loop_filter_across_tiles"`
	WPP             bool   `json:"entropy_coding_sync"`
}

type mctsView struct {
	NAL      int  `json:"nal"`
	EachTile bool `json:"each_tile_one_tile_set"`
	SetCount int  `json:"set_count"`
	ExactAll bool `json:"mc_all_tiles_exact_sample_value_match"`
}

type outputView struct {
	NALCount   int           `json:"nal_count"`
	SPS        []spsView     `json:"sps"`
	PPS        []ppsView     `json:"pps"`
	MCTS       []mctsView    `json:"mcts"`
	Extraction int           `json:"mcts_extraction_info_sets"`
	Report     *audit.Report `json:"report"`
}

func buildOutput(stream *hevc.Stream, report *audit.Report) outputView {
	out := outputView{NALCount: len(stream.NALs), Report: report}
	spsIDs := make([]uint32, 0, len(stream.SPS))
	for id := range stream.SPS {
		spsIDs = append(spsIDs, id)
	}
	sort.Slice(spsIDs, func(i, j int) bool { return spsIDs[i] < spsIDs[j] })
	for _, id := range spsIDs {
		s := stream.SPS[id]
		out.SPS = append(out.SPS, spsView{
			ID:          s.ID,
			Size:        fmt.Sprintf("%dx%d", s.Width, s.Height),
			CropSize:    fmt.Sprintf("%dx%d", s.CroppedWidth(), s.CroppedHeight()),
			CTBLog2Size: int(s.CtbLog2SizeY),
			CTBGrid:     fmt.Sprintf("%dx%d", s.PicWidthInCtbsY, s.PicHeightInCtbsY),
			BitDepth:    int(s.BitDepthLuma),
		})
	}
	ppsIDs := make([]uint32, 0, len(stream.PPS))
	for id := range stream.PPS {
		ppsIDs = append(ppsIDs, id)
	}
	sort.Slice(ppsIDs, func(i, j int) bool { return ppsIDs[i] < ppsIDs[j] })
	for _, id := range ppsIDs {
		p := stream.PPS[id]
		out.PPS = append(out.PPS, ppsView{
			ID:              p.ID,
			SPSID:           p.SPSID,
			TilesEnabled:    p.TilesEnabled,
			TileGrid:        fmt.Sprintf("%dx%d", p.TileColumnCount(), p.TileRowCount()),
			LoopAcrossTiles: p.LoopFilterAcrossTiles,
			WPP:             p.EntropyCodingSync,
		})
	}
	for _, event := range stream.MCTS {
		if event.Message.MCTS == nil {
			continue
		}
		out.MCTS = append(out.MCTS, mctsView{
			NAL:      event.NALIndex,
			EachTile: event.Message.MCTS.EachTileOneTileSet,
			SetCount: len(event.Message.MCTS.Sets),
			ExactAll: event.Message.MCTS.MCAllTilesExactMatch,
		})
	}
	out.Extraction = len(stream.Extraction)
	return out
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printHuman(stream *hevc.Stream, report *audit.Report) {
	fmt.Printf("NAL units: %d, pictures: %d\n", len(stream.NALs), len(stream.Pictures))
	spsIDs := make([]uint32, 0, len(stream.SPS))
	for id := range stream.SPS {
		spsIDs = append(spsIDs, id)
	}
	sort.Slice(spsIDs, func(i, j int) bool { return spsIDs[i] < spsIDs[j] })
	for _, id := range spsIDs {
		s := stream.SPS[id]
		fmt.Printf("SPS id=%d size=%dx%d crop=%dx%d CTB=%dx%d ctbLog2=%d\n",
			s.ID, s.Width, s.Height, s.CroppedWidth(), s.CroppedHeight(),
			s.PicWidthInCtbsY, s.PicHeightInCtbsY, s.CtbLog2SizeY)
	}
	ppsIDs := make([]uint32, 0, len(stream.PPS))
	for id := range stream.PPS {
		ppsIDs = append(ppsIDs, id)
	}
	sort.Slice(ppsIDs, func(i, j int) bool { return ppsIDs[i] < ppsIDs[j] })
	for _, id := range ppsIDs {
		p := stream.PPS[id]
		fmt.Printf("PPS id=%d sps=%d tiles=%dx%d loop_across_tiles=%t wpp=%t\n",
			p.ID, p.SPSID, p.TileColumnCount(), p.TileRowCount(),
			p.LoopFilterAcrossTiles, p.EntropyCodingSync)
	}
	for _, event := range stream.MCTS {
		m := event.Message.MCTS
		if m == nil {
			continue
		}
		fmt.Printf("MCTS SEI nal=%d each_tile=%t sets=%d exact_all=%t\n",
			event.NALIndex, m.EachTileOneTileSet, len(m.Sets), m.MCAllTilesExactMatch)
	}
	if report.Target != nil {
		fmt.Printf("selected MCTS: index=%d tiles=%v size-CTBs=%d\n",
			report.Target.Index, report.TargetTiles, len(report.Target.Tiles))
	}
	if len(report.Pictures) > 0 {
		fmt.Printf("%-5s %-8s %-6s %-7s %-8s %s\n", "pic", "NAL", "IRAP", "slices", "target", "mixed")
		for _, p := range report.Pictures {
			fmt.Printf("%-5d %-8d %-6t %-7d %-8d %v\n",
				p.Index, p.FirstNAL, p.IRAP, p.Slices, len(p.TargetSlices), p.MixedSlices)
		}
	}
	if len(report.Findings) > 0 {
		fmt.Print(audit.FormatFindings(report.Findings))
	}
	fmt.Printf("result: %d error(s), %d warning(s), extraction_ready=%t\n",
		report.Errors, report.Warnings, report.ExtractionReady)
}
