package audit

import (
	"fmt"
	"sort"

	"mcts/hevc"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Picture  int      `json:"picture,omitempty"`
	NAL      int      `json:"nal,omitempty"`
	Message  string   `json:"message"`
}

type Options struct {
	MCTSID            *uint32
	MCTSIndex         *int
	RequireStartIRAP  bool
	RequireMCTS       bool
	CheckExtractReady bool
}

type Target struct {
	Message *hevc.TemporalMCTS
	Index   int
	ID      *uint32
	Tiles   map[uint32]struct{}
	Grid    *hevc.TileGrid
}

type PictureResult struct {
	Index              int     `json:"index"`
	FirstNAL           int     `json:"first_nal"`
	IRAP               bool    `json:"irap"`
	NALType            uint8   `json:"nal_type"`
	Slices             int     `json:"slices"`
	TargetSlices       []int   `json:"target_slices,omitempty"`
	MixedSlices        []int   `json:"mixed_slices,omitempty"`
	CoveredCTBs        int     `json:"covered_ctbs"`
	TargetCTBs         int     `json:"target_ctbs"`
	FirstTargetAddress *uint32 `json:"first_target_address,omitempty"`
}

type Report struct {
	Target          *Target         `json:"target,omitempty"`
	TargetTiles     []uint32        `json:"target_tiles,omitempty"`
	Pictures        []PictureResult `json:"pictures"`
	Findings        []Finding       `json:"findings"`
	ExtractionReady bool            `json:"extraction_ready"`
	Errors          int             `json:"errors"`
	Warnings        int             `json:"warnings"`
}

func Analyze(stream *hevc.Stream, opt Options) (*Report, error) {
	if stream == nil {
		return nil, fmt.Errorf("nil stream")
	}
	report := &Report{}
	for _, err := range stream.Errors {
		addFinding(report, Finding{
			Code: "PARSE", Severity: SeverityError, Message: err.Error(),
		})
	}
	target, err := FindTarget(stream, opt)
	if err != nil {
		if opt.RequireMCTS {
			addFinding(report, Finding{Code: "MCTS_MISSING", Severity: SeverityError, Message: err.Error()})
		} else {
			addFinding(report, Finding{Code: "MCTS_NOT_SELECTED", Severity: SeverityWarning, Message: err.Error()})
		}
		for _, pic := range stream.Pictures {
			pr := PictureResult{
				Index: pic.Index, FirstNAL: pic.FirstNAL, IRAP: pic.IRAP, Slices: len(pic.Slices),
			}
			if len(pic.Slices) > 0 {
				pr.NALType = pic.Slices[0].NALType
			}
			report.Pictures = append(report.Pictures, pr)
		}
		checkStandalone(stream, report)
		checkResync(stream, report, opt)
		finalize(report)
		return report, nil
	}
	report.Target = target
	for id := range target.Tiles {
		report.TargetTiles = append(report.TargetTiles, id)
	}
	sort.Slice(report.TargetTiles, func(i, j int) bool { return report.TargetTiles[i] < report.TargetTiles[j] })
	validateMCTSDeclaration(target, report)
	validatePictures(stream, target, report, opt)
	checkStandalone(stream, report)
	validateBoundaryFilters(stream, target, report)
	validateExtractionInfo(stream, target, report, opt)
	checkResync(stream, report, opt)
	if opt.CheckExtractReady && !report.ExtractionReady {
		addFinding(report, Finding{
			Code:     "EXTRACT_UNSAFE",
			Severity: SeverityError,
			Message:  "no conforming replacement parameter sets were found; refusing tile-coordinate cropping",
		})
	}
	finalize(report)
	return report, nil
}

func FindTarget(stream *hevc.Stream, opt Options) (*Target, error) {
	if opt.MCTSID == nil && opt.MCTSIndex == nil {
		if len(stream.MCTS) == 0 {
			return nil, fmt.Errorf("no temporal motion-constrained tile sets SEI found")
		}
		msg := stream.MCTS[0].Message.MCTS
		if msg == nil {
			return nil, fmt.Errorf("MCTS SEI could not be parsed")
		}
		if !msg.EachTileOneTileSet && len(msg.Sets) != 1 {
			return nil, fmt.Errorf("multiple MCTS sets present; select one with --mcts-id or --mcts-index")
		}
	}
	var chosen *Target
	for _, event := range stream.MCTS {
		msg := event.Message.MCTS
		if msg == nil {
			continue
		}
		if msg.EachTileOneTileSet {
			if opt.MCTSID != nil {
				continue
			}
			grid, err := gridForFirstPicture(stream)
			if err != nil {
				return nil, err
			}
			tileCount := grid.Columns * grid.Rows
			idx := 0
			if opt.MCTSIndex != nil {
				idx = *opt.MCTSIndex
			}
			if idx < 0 || uint32(idx) >= tileCount {
				return nil, fmt.Errorf("MCTS index %d is outside tile count %d", idx, tileCount)
			}
			if chosen != nil {
				continue
			}
			chosen = &Target{
				Message: msg,
				Index:   idx,
				Tiles:   map[uint32]struct{}{uint32(idx): {}},
				Grid:    grid,
			}
			continue
		}
		for i := range msg.Sets {
			set := &msg.Sets[i]
			if opt.MCTSID != nil && set.ID != *opt.MCTSID {
				continue
			}
			if opt.MCTSIndex != nil && i != *opt.MCTSIndex {
				continue
			}
			grid, err := gridForFirstPicture(stream)
			if err != nil {
				return nil, err
			}
			tiles, err := expandTileRects(grid, set.TileRects)
			if err != nil {
				return nil, fmt.Errorf("MCTS set %d: %w", i, err)
			}
			if chosen != nil {
				continue
			}
			id := set.ID
			chosen = &Target{
				Message: msg,
				Index:   i,
				ID:      &id,
				Tiles:   tiles,
				Grid:    grid,
			}
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("requested MCTS set was not found")
	}
	return chosen, nil
}
