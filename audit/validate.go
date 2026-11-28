package audit

import (
	"fmt"
	"reflect"

	"mcts/hevc"
)

func validateMCTSDeclaration(target *Target, report *Report) {
	msg := target.Message
	if len(target.Tiles) == 0 {
		addFinding(report, Finding{
			Code: "MCTS_EMPTY", Severity: SeverityError,
			Message: "selected MCTS contains no tiles",
		})
	}
	if msg.EachTileOneTileSet {
		if msg.MCAllTilesExactMatch && len(target.Tiles) != 1 {
			addFinding(report, Finding{
				Code: "MCTS_EACH_TILE_CONFLICT", Severity: SeverityError,
				Message: "each_tile_one_tile_set_flag is set but more than one tile was selected",
			})
		}
		return
	}
	if target.Index < 0 || target.Index >= len(msg.Sets) {
		return
	}
	set := msg.Sets[target.Index]
	if set.TierLevelPresent && len(set.TileRects) != 1 {
		addFinding(report, Finding{
			Code: "MCTS_TIER_RECT", Severity: SeverityError,
			Message: "mcts_tier_level_idc_present_flag requires a single tile rectangle",
		})
	}
	if set.ID >= 256 && set.ID <= 511 {
		addFinding(report, Finding{
			Code: "MCTS_RESERVED_ID", Severity: SeverityWarning,
			Message: fmt.Sprintf("mcts_id %d is reserved and must be ignored", set.ID),
		})
	}
}

func validatePictures(stream *hevc.Stream, target *Target, report *Report, opt Options) {
	if len(stream.Pictures) == 0 {
		addFinding(report, Finding{
			Code: "NO_PICTURES", Severity: SeverityError,
			Message: "stream contains no VCL pictures",
		})
		return
	}
	targetCTBs := target.Grid.CountCTBsInTiles(target.Tiles)
	for _, pic := range stream.Pictures {
		pr := PictureResult{
			Index:      pic.Index,
			FirstNAL:   pic.FirstNAL,
			IRAP:       pic.IRAP,
			Slices:     len(pic.Slices),
			TargetCTBs: int(targetCTBs),
		}
		if len(pic.Slices) > 0 {
			pr.NALType = pic.Slices[0].NALType
		}
		if pic.MCTS == nil {
			addFinding(report, Finding{
				Code: "MCTS_SCOPE_MISSING", Severity: SeverityWarning, Picture: pic.Index,
				Message: "picture is outside the active MCTS SEI scope",
			})
			report.Pictures = append(report.Pictures, pr)
			continue
		}
		if !reflect.DeepEqual(pic.MCTS, target.Message) {
			addFinding(report, Finding{
				Code: "MCTS_SCOPE_CHANGED", Severity: SeverityError, Picture: pic.Index,
				Message: "temporal MCTS SEI changes during the stream; extract one scope instead of mixing tile sets",
			})
			report.Pictures = append(report.Pictures, pr)
			continue
		}
		covered := make([]bool, target.Grid.PicSizeInCtbsY)
		var firstTarget *hevc.SliceInfo
		var firstTargetTS uint32
		for i := 0; i < len(pic.Slices); i++ {
			si := pic.Slices[i]
			if si.Grid == nil {
				addFinding(report, Finding{
					Code: "SLICE_GRID", Severity: SeverityError, Picture: pic.Index, NAL: si.NALIndex,
					Message: "slice has no derivable tile grid",
				})
				continue
			}
			if !sameGrid(si.Grid, target.Grid) {
				addFinding(report, Finding{
					Code: "MCTS_TILE_STRUCTURE", Severity: SeverityError, Picture: pic.Index, NAL: si.NALIndex,
					Message: "PPS tile grid differs from the MCTS declaration; extracting tile coordinates would be ambiguous",
				})
				continue
			}
			start := si.Grid.CtbAddrRsToTs[si.Header.Address]
			next := si.Grid.PicSizeInCtbsY
			if i+1 < len(pic.Slices) && pic.Slices[i+1].Grid != nil {
				next = pic.Slices[i+1].Grid.CtbAddrRsToTs[pic.Slices[i+1].Header.Address]
			}
			if next <= start {
				addFinding(report, Finding{
					Code: "SLICE_ORDER", Severity: SeverityError, Picture: pic.Index, NAL: si.NALIndex,
					Message: fmt.Sprintf("slice CTB start %d is not after the previous slice", start),
				})
				continue
			}
			intersects, inside := false, true
			for ts := start; ts < next; ts++ {
				if _, ok := target.Tiles[si.Grid.TileIDAtTs[ts]]; ok {
					intersects = true
					covered[ts] = true
				} else {
					inside = false
				}
			}
			switch {
			case intersects && !inside:
				pr.MixedSlices = append(pr.MixedSlices, si.NALIndex)
				addFinding(report, Finding{
					Code: "SLICE_CROSSES_MCTS", Severity: SeverityError, Picture: pic.Index, NAL: si.NALIndex,
					Message: fmt.Sprintf("slice_segment_address %d covers CTBs in both target and external tiles; it cannot be extracted",
						si.Header.Address),
				})
			case inside:
				pr.TargetSlices = append(pr.TargetSlices, si.NALIndex)
				addr := si.Header.Address
				if firstTarget == nil {
					firstTarget = si
					firstTargetTS = start
					pr.FirstTargetAddress = &addr
				}
			}
		}
		if len(pr.TargetSlices) == 0 {
			if pic.MCTS != nil {
				addFinding(report, Finding{
					Code: "MCTS_NO_SLICES", Severity: SeverityError, Picture: pic.Index,
					Message: "picture has no slice contained in the selected MCTS",
				})
			}
			report.Pictures = append(report.Pictures, pr)
			continue
		}
		expectedFirst := firstSelectedCTB(target)
		if firstTargetTS != expectedFirst {
			addFinding(report, Finding{
				Code: "MCTS_FIRST_SLICE", Severity: SeverityError, Picture: pic.Index,
				NAL: firstTarget.NALIndex,
				Message: fmt.Sprintf("first selected slice starts at CTB %d, expected MCTS first CTB %d",
					firstTargetTS, expectedFirst),
			})
		}
		if firstTarget.Header.Dependent {
			addFinding(report, Finding{
				Code: "MCTS_DEPENDENT_START", Severity: SeverityError, Picture: pic.Index,
				NAL:     firstTarget.NALIndex,
				Message: "first selected slice is dependent on an external independent slice",
			})
		}
		for ts, ok := range covered {
			if !ok {
				continue
			}
			if _, in := target.Tiles[target.Grid.TileIDAtTs[uint32(ts)]]; in {
				pr.CoveredCTBs++
			}
		}
		if pr.CoveredCTBs != pr.TargetCTBs {
			addFinding(report, Finding{
				Code: "MCTS_COVERAGE", Severity: SeverityError, Picture: pic.Index,
				Message: fmt.Sprintf("selected MCTS covers %d of %d CTBs", pr.CoveredCTBs, pr.TargetCTBs),
			})
		}
		report.Pictures = append(report.Pictures, pr)
	}
}

func validateBoundaryFilters(stream *hevc.Stream, target *Target, report *Report) {
	hasExternalBoundary := false
	for id := range target.Tiles {
		if mctsTileHasExternalNeighbor(id, target) {
			hasExternalBoundary = true
			break
		}
	}
	if !hasExternalBoundary {
		return
	}
	for _, pic := range stream.Pictures {
		for _, si := range pic.Slices {
			if si.PPS == nil || si.PPS.SPS == nil {
				continue
			}
			if _, in := target.Tiles[si.TileID]; !in {
				continue
			}
			if si.PPS.LoopFilterAcrossTiles {
				addFinding(report, Finding{
					Code: "MCTS_FILTER_ACROSS_TILES", Severity: SeverityWarning,
					Picture: pic.Index, NAL: si.NALIndex,
					Message: "loop_filter_across_tiles_enabled_flag=1 at an MCTS boundary; replacement PPS must make the boundary a picture boundary or disable cross-tile filtering",
				})
				break
			}
		}
		if pic.MCTS == nil {
			continue
		}
	}
	for _, pic := range stream.Pictures {
		for _, si := range pic.Slices {
			if _, in := target.Tiles[si.TileID]; !in || si.Header == nil {
				continue
			}
			if si.Header.LoopFilterAcrossSlices && si.PPS != nil && si.PPS.LoopFilterAcrossSlices {
				addFinding(report, Finding{
					Code: "MCTS_FILTER_ACROSS_SLICES", Severity: SeverityWarning,
					Picture: pic.Index, NAL: si.NALIndex,
					Message: "slice loop filtering is enabled across a slice boundary that may coincide with the MCTS boundary",
				})
				break
			}
		}
	}
}

func validateExtractionInfo(stream *hevc.Stream, target *Target, report *Report, opt Options) {
	for _, event := range stream.Extraction {
		info := event.Message.Extract
		if info == nil {
			continue
		}
		for _, set := range info.Sets {
			if !containsMCTSIndex(set.MCTSSets, target.Index) {
				continue
			}
			if len(set.ReplacementSPS) == 0 || len(set.PPS) == 0 {
				addFinding(report, Finding{
					Code: "MCTS_REPLACEMENT_PS", Severity: SeverityError, NAL: event.NALIndex,
					Message: "MCTS extraction info set has no replacement SPS/PPS",
				})
				continue
			}
			wantW, wantH := targetLumaSize(target)
			ok := false
			for _, sps := range set.ReplacementSPS {
				if sps.CroppedWidth() == wantW && sps.CroppedHeight() == wantH {
					ok = true
				}
			}
			if !ok {
				addFinding(report, Finding{
					Code: "MCTS_REPLACEMENT_SIZE", Severity: SeverityError, NAL: event.NALIndex,
					Message: fmt.Sprintf("replacement SPS size does not match selected MCTS %dx%d", wantW, wantH),
				})
				continue
			}
			report.ExtractionReady = true
			addFinding(report, Finding{
				Code: "MCTS_REPLACEMENT_FOUND", Severity: SeverityInfo, NAL: event.NALIndex,
				Message: "conforming replacement VPS/SPS/PPS are available for extraction",
			})
			return
		}
	}
	if opt.CheckExtractReady {
		addFinding(report, Finding{
			Code: "MCTS_REPLACEMENT_MISSING", Severity: SeverityError,
			Message: "MCTS extraction information sets SEI (type 158) with matching replacement parameter sets is absent",
		})
	}
}
