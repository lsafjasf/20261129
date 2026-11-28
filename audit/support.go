package audit

import (
	"fmt"
	"sort"
	"strings"

	"mcts/hevc"
)

func addFinding(r *Report, f Finding) {
	r.Findings = append(r.Findings, f)
}

func finalize(r *Report) {
	sort.SliceStable(r.Findings, func(i, j int) bool {
		if r.Findings[i].Picture != r.Findings[j].Picture {
			return r.Findings[i].Picture < r.Findings[j].Picture
		}
		return r.Findings[i].NAL < r.Findings[j].NAL
	})
	for _, f := range r.Findings {
		switch f.Severity {
		case SeverityError:
			r.Errors++
		case SeverityWarning:
			r.Warnings++
		}
	}
}

func gridForFirstPicture(stream *hevc.Stream) (*hevc.TileGrid, error) {
	for _, pic := range stream.Pictures {
		for _, si := range pic.Slices {
			if si.Grid != nil {
				return si.Grid, nil
			}
		}
	}
	return nil, fmt.Errorf("cannot derive a tile grid from any slice")
}

func expandTileRects(grid *hevc.TileGrid, rects []hevc.TileRect) (map[uint32]struct{}, error) {
	out := make(map[uint32]struct{})
	for _, rect := range rects {
		tiles, err := grid.TileRectangle(rect.TopLeft, rect.BottomRight)
		if err != nil {
			return nil, err
		}
		for _, id := range tiles {
			out[id] = struct{}{}
		}
	}
	return out, nil
}

func sameGrid(a, b *hevc.TileGrid) bool {
	if a == nil || b == nil || a.Columns != b.Columns || a.Rows != b.Rows ||
		a.PicWidthInCtbsY != b.PicWidthInCtbsY || a.PicHeightInCtbsY != b.PicHeightInCtbsY {
		return false
	}
	for i := range a.ColumnWidth {
		if a.ColumnWidth[i] != b.ColumnWidth[i] {
			return false
		}
	}
	for i := range a.RowHeight {
		if a.RowHeight[i] != b.RowHeight[i] {
			return false
		}
	}
	return true
}

func firstSelectedCTB(target *Target) uint32 {
	for ts := uint32(0); ts < target.Grid.PicSizeInCtbsY; ts++ {
		if _, ok := target.Tiles[target.Grid.TileIDAtTs[ts]]; ok {
			return ts
		}
	}
	return 0
}

func targetLumaSize(target *Target) (uint32, uint32) {
	if target == nil || target.Grid == nil || len(target.Tiles) == 0 {
		return 0, 0
	}
	minCol, minRow := target.Grid.Columns, target.Grid.Rows
	maxCol, maxRow := uint32(0), uint32(0)
	for id := range target.Tiles {
		col, row := id%target.Grid.Columns, id/target.Grid.Columns
		if col < minCol {
			minCol = col
		}
		if col > maxCol {
			maxCol = col
		}
		if row < minRow {
			minRow = row
		}
		if row > maxRow {
			maxRow = row
		}
	}
	var w, h uint32
	for col := minCol; col <= maxCol; col++ {
		w += target.Grid.ColumnWidthLuma[col]
	}
	for row := minRow; row <= maxRow; row++ {
		h += target.Grid.RowHeightLuma[row]
	}
	return w, h
}

func mctsTileHasExternalNeighbor(tile uint32, target *Target) bool {
	g := target.Grid
	col, row := tile%g.Columns, tile/g.Columns
	neighbors := [][2]uint32{{col - 1, row}, {col + 1, row}, {col, row - 1}, {col, row + 1}}
	for _, n := range neighbors {
		if n[0] >= g.Columns || n[1] >= g.Rows {
			continue
		}
		id := n[1]*g.Columns + n[0]
		if _, ok := target.Tiles[id]; !ok {
			return true
		}
	}
	return false
}

func containsMCTSIndex(sets [][]uint32, index int) bool {
	for _, set := range sets {
		for _, id := range set {
			if int(id) == index {
				return true
			}
		}
	}
	return false
}

func checkStandalone(stream *hevc.Stream, report *Report) {
	for _, pic := range stream.Pictures {
		if len(pic.Slices) == 0 {
			continue
		}
		if !pic.Slices[0].Header.FirstSegment {
			addFinding(report, Finding{
				Code: "STANDALONE_FIRST_SLICE", Severity: SeverityError,
				Picture: pic.Index, NAL: pic.Slices[0].NALIndex,
				Message: "coded picture does not begin with first_slice_segment_in_pic_flag=1",
			})
		}
		var prevTS uint32
		for i, si := range pic.Slices {
			if si.Grid == nil || si.Header == nil {
				continue
			}
			ts := si.Grid.CtbAddrRsToTs[si.Header.Address]
			if i == 0 && ts != 0 {
				addFinding(report, Finding{
					Code: "STANDALONE_ADDRESS", Severity: SeverityError,
					Picture: pic.Index, NAL: si.NALIndex,
					Message: fmt.Sprintf("first slice starts at CTB %d instead of 0", ts),
				})
			}
			if i > 0 && ts <= prevTS {
				addFinding(report, Finding{
					Code: "STANDALONE_ORDER", Severity: SeverityError,
					Picture: pic.Index, NAL: si.NALIndex,
					Message: "slice_segment_address is not in increasing CTB tile-scan order",
				})
			}
			prevTS = ts
			if si.PPS != nil && si.PPS.EntropyCodingSync {
				if len(si.Header.EntryPointOffsets) == 0 {
					startY := ts / si.Grid.PicWidthInCtbsY
					end := si.Grid.PicSizeInCtbsY
					if i+1 < len(pic.Slices) && pic.Slices[i+1].Grid != nil {
						end = pic.Slices[i+1].Grid.CtbAddrRsToTs[pic.Slices[i+1].Header.Address]
					}
					endY := (end - 1) / si.Grid.PicWidthInCtbsY
					if endY > startY {
						addFinding(report, Finding{
							Code: "RESYNC_ENTRY_POINTS_MISSING", Severity: SeverityWarning,
							Picture: pic.Index, NAL: si.NALIndex,
							Message: "entropy_coding_sync_enabled_flag=1 but the slice has no WPP entry point offsets",
						})
					}
				}
			}
		}
	}
}

func checkResync(stream *hevc.Stream, report *Report, opt Options) {
	if !opt.RequireStartIRAP {
		return
	}
	start := 0
	for start < len(stream.Pictures) && stream.Pictures[start].MCTS == nil {
		start++
	}
	if start == len(stream.Pictures) {
		start = 0
	}
	if len(stream.Pictures) == 0 {
		return
	}
	first := stream.Pictures[start]
	if !first.IRAP {
		msg := "first picture is not an IRAP; the extracted stream has no independent decoding start point"
		if first.Recovery != nil {
			msg += fmt.Sprintf(" (recovery_point recovery_frame_cnt=%d does not reset reference state at frame 0)",
				first.Recovery.RecoveryFrameCnt)
		}
		addFinding(report, Finding{
			Code: "RESYNC_MISSING_IRAP", Severity: SeverityError, Picture: first.Index,
			Message: msg,
		})
	}
	firstType := uint8(0)
	if len(first.Slices) > 0 {
		firstType = first.Slices[0].NALType
	}
	openGOP := firstType == hevc.NALCRA ||
		(firstType >= hevc.NALBLAWLP && firstType <= hevc.NALBLANLP)
	for _, pic := range stream.Pictures[start+1:] {
		if pic.IRAP {
			openGOP = false
			continue
		}
		if openGOP && len(pic.Slices) > 0 {
			for _, si := range pic.Slices {
				if si.NALType == hevc.NALRASLN || si.NALType == hevc.NALRASLR {
					addFinding(report, Finding{
						Code: "RESYNC_RASL", Severity: SeverityError,
						Picture: pic.Index, NAL: si.NALIndex,
						Message: "RASL picture follows an open-GOP resynchronization point and may reference pictures outside the extracted stream",
					})
					openGOP = false
					break
				}
			}
		}
	}
	if len(stream.Pictures) > 0 && first.Recovery != nil {
		addFinding(report, Finding{
			Code: "RESYNC_RECOVERY_POINT", Severity: SeverityInfo, Picture: first.Index,
			Message: fmt.Sprintf("recovery point present: recovery_frame_cnt=%d exact_match=%t broken_link=%t",
				first.Recovery.RecoveryFrameCnt, first.Recovery.ExactMatchFlag, first.Recovery.BrokenLinkFlag),
		})
	}
}

func FormatFindings(findings []Finding) string {
	var b strings.Builder
	for _, f := range findings {
		fmt.Fprintf(&b, "[%s] %s", f.Severity, f.Code)
		if f.Picture != 0 || f.NAL != 0 {
			fmt.Fprintf(&b, " (pic=%d nal=%d)", f.Picture, f.NAL)
		}
		fmt.Fprintf(&b, ": %s\n", f.Message)
	}
	return b.String()
}
