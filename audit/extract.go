package audit

import (
	"fmt"

	"mcts/hevc"
)

type ExtractOptions struct {
	MaxTemporalID *uint8
}

func Extract(stream *hevc.Stream, target *Target, opt ExtractOptions) ([]byte, error) {
	_, extractSet, err := extractionSetForTarget(stream, target)
	if err != nil {
		return nil, err
	}
	_, newPPSByID, newGrid, err := validateReplacementSets(target, extractSet)
	if err != nil {
		return nil, err
	}
	targetTS := targetCTBSequence(target)
	if uint32(len(targetTS)) != newGrid.PicSizeInCtbsY {
		return nil, fmt.Errorf("replacement picture has %d CTBs but MCTS has %d",
			newGrid.PicSizeInCtbsY, len(targetTS))
	}
	newTS := make(map[uint32]uint32, len(targetTS))
	for i, ts := range targetTS {
		newTS[ts] = uint32(i)
	}
	rewritten := make(map[int][]byte)
	for _, pic := range stream.Pictures {
		kept, err := retainedSlices(target, pic)
		if err != nil {
			return nil, err
		}
		if len(kept) == 0 {
			continue
		}
		firstKept := true
		lastIndependentKept := false
		for i, si := range pic.Slices {
			isKept := kept[i]
			if !isKept {
				if !si.Header.Dependent {
					lastIndependentKept = false
				}
				continue
			}
			if si.Header.Dependent && !lastIndependentKept {
				return nil, fmt.Errorf("picture %d NAL %d: retained dependent slice starts from an external independent slice",
					pic.Index, si.NALIndex)
			}
			origTS := si.Grid.CtbAddrRsToTs[si.Header.Address]
			mappedTS, ok := newTS[origTS]
			if !ok {
				return nil, fmt.Errorf("picture %d NAL %d: slice start CTB %d is not in selected MCTS",
					pic.Index, si.NALIndex, origTS)
			}
			first := firstKept
			firstKept = false
			dep := si.Header.Dependent
			if first {
				if dep {
					return nil, fmt.Errorf("picture %d NAL %d: first retained slice is dependent",
						pic.Index, si.NALIndex)
				}
				dep = false
			}
			newPPS := newPPSByID[si.Header.PPSID]
			if newPPS == nil {
				return nil, fmt.Errorf("replacement PPS %d is missing", si.Header.PPSID)
			}
			ppsGrid, err := hevc.NewTileGrid(newPPS.SPS, newPPS)
			if err != nil {
				return nil, fmt.Errorf("replacement PPS %d: %w", newPPS.ID, err)
			}
			if uint32(len(targetTS)) != ppsGrid.PicSizeInCtbsY {
				return nil, fmt.Errorf("replacement PPS %d picture has %d CTBs, want %d",
					newPPS.ID, ppsGrid.PicSizeInCtbsY, len(targetTS))
			}
			newAddr := ppsGrid.CtbAddrTsToRs[mappedTS]
			if dep && !newPPS.DependentSliceSegments {
				return nil, fmt.Errorf("picture %d NAL %d: replacement PPS disables dependent slice segments",
					pic.Index, si.NALIndex)
			}
			rbsp, err := stream.NALs[si.NALIndex].Unit.RBSP()
			if err != nil {
				return nil, err
			}
			nal, err := rewriteSliceNAL(rbsp, stream.NALs[si.NALIndex].Unit.Header, si, newPPS, first, dep, newAddr)
			if err != nil {
				return nil, fmt.Errorf("picture %d NAL %d: %w", pic.Index, si.NALIndex, err)
			}
			rewritten[si.NALIndex] = nal
			if !si.Header.Dependent {
				lastIndependentKept = true
			}
		}
	}
	if len(rewritten) == 0 {
		return nil, fmt.Errorf("no slice can be retained")
	}
	return assembleExtracted(stream, extractSet, rewritten, opt)
}

func extractionSetForTarget(stream *hevc.Stream, target *Target) (hevc.SEIEvent, *hevc.ExtractionInfoSet, error) {
	for _, event := range stream.Extraction {
		info := event.Message.Extract
		if info == nil {
			continue
		}
		for i := range info.Sets {
			if containsMCTSIndex(info.Sets[i].MCTSSets, target.Index) {
				return event, &info.Sets[i], nil
			}
		}
	}
	return hevc.SEIEvent{}, nil, fmt.Errorf("MCTS extraction information sets SEI with replacement parameter sets is required")
}

func validateReplacementSets(target *Target, set *hevc.ExtractionInfoSet) (*hevc.SPS, map[uint32]*hevc.PPS, *hevc.TileGrid, error) {
	wantW, wantH := targetLumaSize(target)
	var newSPS *hevc.SPS
	for _, sps := range set.ReplacementSPS {
		if sps.CroppedWidth() == wantW && sps.CroppedHeight() == wantH {
			newSPS = sps
			break
		}
	}
	if newSPS == nil {
		return nil, nil, nil, fmt.Errorf("no replacement SPS has the selected MCTS size %dx%d", wantW, wantH)
	}
	newPPSByID := make(map[uint32]*hevc.PPS)
	for i := range set.PPS {
		pps := set.PPS[i].Parsed
		if pps == nil {
			return nil, nil, nil, fmt.Errorf("replacement PPS could not be parsed")
		}
		if pps.SPS != nil && pps.SPS.ID != newSPS.ID {
			continue
		}
		newPPSByID[pps.ID] = pps
	}
	if len(newPPSByID) == 0 {
		return nil, nil, nil, fmt.Errorf("no replacement PPS refers to replacement SPS %d", newSPS.ID)
	}
	wantCTBs := len(targetCTBSequence(target))
	for _, pps := range newPPSByID {
		grid, err := hevc.NewTileGrid(pps.SPS, pps)
		if err == nil && int(grid.PicSizeInCtbsY) == wantCTBs {
			return newSPS, newPPSByID, grid, nil
		}
	}
	return nil, nil, nil, fmt.Errorf("cannot derive a replacement tile grid with %d CTBs", wantCTBs)
}

func retainedSlices(target *Target, pic *hevc.Picture) ([]bool, error) {
	if pic.MCTS == nil {
		return nil, nil
	}
	kept := make([]bool, len(pic.Slices))
	covered := make([]bool, target.Grid.PicSizeInCtbsY)
	for i, si := range pic.Slices {
		if si.Grid == nil || si.Header == nil {
			return nil, fmt.Errorf("picture %d has an unparsed slice", pic.Index)
		}
		if !sameGrid(si.Grid, target.Grid) {
			return nil, fmt.Errorf("picture %d has a different PPS tile grid", pic.Index)
		}
		start := si.Grid.CtbAddrRsToTs[si.Header.Address]
		next := si.Grid.PicSizeInCtbsY
		if i+1 < len(pic.Slices) && pic.Slices[i+1].Grid != nil {
			next = pic.Slices[i+1].Grid.CtbAddrRsToTs[pic.Slices[i+1].Header.Address]
		}
		if next <= start {
			return nil, fmt.Errorf("picture %d has out-of-order slice addresses", pic.Index)
		}
		intersects, inside := false, true
		for ts := start; ts < next; ts++ {
			if _, ok := target.Tiles[si.Grid.TileIDAtTs[ts]]; ok {
				intersects = true
			} else {
				inside = false
			}
		}
		if intersects && !inside {
			return nil, fmt.Errorf("picture %d NAL %d crosses the MCTS boundary; refusing to copy a mixed slice",
				pic.Index, si.NALIndex)
		}
		if inside {
			kept[i] = true
			for ts := start; ts < next; ts++ {
				covered[ts] = true
			}
		}
	}
	first := -1
	for i, ok := range kept {
		if ok {
			first = i
			break
		}
	}
	if first < 0 {
		return nil, fmt.Errorf("picture %d has no slice in the selected MCTS", pic.Index)
	}
	startTS := pic.Slices[first].Grid.CtbAddrRsToTs[pic.Slices[first].Header.Address]
	if startTS != firstSelectedCTB(target) {
		return nil, fmt.Errorf("picture %d first retained slice starts at CTB %d, expected %d",
			pic.Index, startTS, firstSelectedCTB(target))
	}
	count := 0
	for ts, ok := range covered {
		if ok {
			if _, in := target.Tiles[target.Grid.TileIDAtTs[uint32(ts)]]; in {
				count++
			}
		}
	}
	if count != len(targetCTBSequence(target)) {
		return nil, fmt.Errorf("picture %d covers %d of %d selected CTBs", pic.Index, count, len(targetCTBSequence(target)))
	}
	return kept, nil
}

func targetCTBSequence(target *Target) []uint32 {
	out := make([]uint32, 0)
	for ts := uint32(0); ts < target.Grid.PicSizeInCtbsY; ts++ {
		if _, ok := target.Tiles[target.Grid.TileIDAtTs[ts]]; ok {
			out = append(out, ts)
		}
	}
	return out
}

func rewriteSliceNAL(rbsp []byte, header hevc.NALHeader, si *hevc.SliceInfo,
	newPPS *hevc.PPS, first, dependent bool, address uint32) ([]byte, error) {
	h := si.Header
	if h.PreAlignBit < h.SuffixStartBit || h.HeaderEndBit > len(rbsp)*8 {
		return nil, fmt.Errorf("invalid recorded slice-header bit positions")
	}
	var w hevc.BitWriter
	w.WriteBit(first)
	if si.NALType >= hevc.NALBLAWLP && si.NALType <= 23 {
		w.WriteBit(h.NoOutput)
	}
	if err := w.WriteUE(h.PPSID); err != nil {
		return nil, err
	}
	if !first {
		if newPPS.DependentSliceSegments {
			w.WriteBit(dependent)
		}
		bits := ceilLog2(newPPS.SPS.PicSizeInCtbsY)
		if address >= newPPS.SPS.PicSizeInCtbsY {
			return nil, fmt.Errorf("new slice address %d exceeds replacement picture", address)
		}
		if err := w.WriteBits(uint64(address), bits); err != nil {
			return nil, err
		}
	}
	if err := hevc.CopyBitRange(&w, rbsp, h.SuffixStartBit, h.PreAlignBit); err != nil {
		return nil, err
	}
	if err := w.WriteByteAlignment(); err != nil {
		return nil, err
	}
	start := h.HeaderEndBit / 8
	if start > len(rbsp) {
		return nil, fmt.Errorf("slice header end exceeds RBSP")
	}
	newRBSP := append(w.Bytes(), rbsp[start:]...)
	return hevc.MakeNAL(header, newRBSP), nil
}

func assembleExtracted(stream *hevc.Stream, set *hevc.ExtractionInfoSet,
	rewritten map[int][]byte, opt ExtractOptions) ([]byte, error) {
	var out []byte
	appendPS := func(typ uint8, tid uint8, rbsp []byte) {
		out = hevc.AppendAnnexB(out, hevc.MakeNAL(hevc.NALHeader{
			Type: typ, LayerID: 0, TemporalID: tid,
		}, rbsp))
	}
	for _, rbsp := range set.VPSRBSP {
		appendPS(hevc.NALVPS, 1, rbsp)
	}
	for _, rbsp := range set.SPSRBSP {
		appendPS(hevc.NALSPS, 1, rbsp)
	}
	for _, pps := range set.PPS {
		appendPS(hevc.NALPPS, pps.TemporalIDPlus1, pps.RBSP)
	}
	for i, pn := range stream.NALs {
		nal, ok := rewritten[i]
		if !ok {
			continue
		}
		if opt.MaxTemporalID != nil && pn.Unit.Header.TemporalID-1 > *opt.MaxTemporalID {
			continue
		}
		out = hevc.AppendAnnexB(out, nal)
	}
	for _, pn := range stream.NALs {
		if pn.Unit.Header.Type == hevc.NALEOS || pn.Unit.Header.Type == hevc.NALEOB {
			out = hevc.AppendAnnexB(out, pn.Unit.Raw)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty extracted bitstream")
	}
	return out, nil
}

func ceilLog2(v uint32) int {
	if v <= 1 {
		return 0
	}
	n := 0
	for x := v - 1; x > 0; x >>= 1 {
		n++
	}
	return n
}
