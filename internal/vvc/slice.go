package vvc

import "fmt"

type paramResolver func(ppsID uint8) (*spsInfo, *ppsInfo)

type sliceHeaderInfo struct {
	embeddedPH bool
	ph         *pictureHeaderInfo
	ppsID      uint8
	aps        []APSUse
}

func parseSliceHeader(
	rbsp []byte,
	currentPH *pictureHeaderInfo,
	currentSPS *spsInfo,
	currentPPS *ppsInfo,
	nalType NALType,
	resolve paramResolver,
) (*sliceHeaderInfo, error) {
	br := newBitReader(rbsp)
	embedded, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sh_picture_header_in_slice_header_flag: %w", err)
	}
	out := &sliceHeaderInfo{embeddedPH: embedded}
	ph, sps, pps := currentPH, currentSPS, currentPPS
	if embedded {
		ph, err = parsePictureHeaderPrefix(br)
		if err != nil {
			return nil, err
		}
		out.ppsID = ph.ppsID
		if resolve != nil {
			sps, pps = resolve(ph.ppsID)
		}
		if sps == nil || pps == nil {
			return out, fmt.Errorf("PPS#%d or its SPS is not available at slice header", ph.ppsID)
		}
		if err := parsePictureHeaderRemainder(br, ph, sps, pps, "slice_header.picture_header"); err != nil {
			return nil, err
		}
		out.aps = append(out.aps, ph.aps...)
	} else {
		if ph == nil || sps == nil || pps == nil {
			return out, fmt.Errorf("slice header has no available picture header")
		}
		out.ppsID = ph.ppsID
	}
	out.ph = ph
	subpicIdx := 0
	if sps.subpicInfo {
		subpicID, err := br.bits(uint(sps.subpicIDLen))
		if err != nil {
			return nil, fmt.Errorf("sh_subpic_id: %w", err)
		}
		for i, id := range pps.subPicIDVal {
			if id == subpicID {
				subpicIdx = i
				break
			}
		}
	}
	sliceAddress := 0
	numSlicesInSubpic := 1
	if subpicIdx < len(pps.numSlicesInSubpic) {
		numSlicesInSubpic = pps.numSlicesInSubpic[subpicIdx]
	}
	if pps.rectSlice && numSlicesInSubpic > 1 {
		bits := ceilLog2(numSlicesInSubpic)
		v, err := br.bits(bits)
		if err != nil {
			return nil, fmt.Errorf("sh_slice_address: %w", err)
		}
		sliceAddress = int(v)
	} else if !pps.rectSlice && pps.numTiles > 1 {
		bits := ceilLog2(pps.numTiles)
		v, err := br.bits(bits)
		if err != nil {
			return nil, fmt.Errorf("sh_slice_address: %w", err)
		}
		sliceAddress = int(v)
	}
	for i := 0; i < int(sps.extraSHBytes)*8; i++ {
		if sps.extraSHBits[i] {
			if _, err := br.flag(); err != nil {
				return nil, fmt.Errorf("sh_extra_bit[%d]: %w", i, err)
			}
		}
	}
	if !pps.rectSlice && pps.numTiles-sliceAddress > 1 {
		if _, err := br.ue(); err != nil {
			return nil, fmt.Errorf("sh_num_tiles_in_slice_minus1: %w", err)
		}
	}
	if ph.interAllowed {
		if _, err := br.ue(); err != nil {
			return nil, fmt.Errorf("sh_slice_type: %w", err)
		}
	}
	switch nalType {
	case NALIDRWRADL, NALIDRNLP, NALCRA, NALGDR:
		if _, err := br.flag(); err != nil {
			return nil, fmt.Errorf("sh_no_output_of_prior_pics_flag: %w", err)
		}
	}
	if sps.alf && !pps.alfInfoInPH {
		uses, err := parseALFRefs(br, sps, "slice_header")
		if err != nil {
			return nil, err
		}
		out.aps = append(out.aps, uses...)
	}
	return out, nil
}

func parseALFRefs(br *bitReader, sps *spsInfo, via string) ([]APSUse, error) {
	enabled, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("alf_enabled_flag: %w", err)
	}
	if !enabled {
		return nil, nil
	}
	n, err := br.bits(3)
	if err != nil {
		return nil, fmt.Errorf("num_alf_aps_ids_luma: %w", err)
	}
	uses := make([]APSUse, 0, n+3)
	for i := uint32(0); i < n; i++ {
		id, err := br.bits(3)
		if err != nil {
			return nil, fmt.Errorf("alf_aps_id_luma[%d]: %w", i, err)
		}
		uses = append(uses, APSUse{Type: APSALF, ID: uint8(id), Via: via})
	}
	cb, cr := false, false
	if sps.chromaFormat != 0 {
		if cb, err = br.flag(); err != nil {
			return nil, fmt.Errorf("alf_cb_enabled_flag: %w", err)
		}
		if cr, err = br.flag(); err != nil {
			return nil, fmt.Errorf("alf_cr_enabled_flag: %w", err)
		}
	}
	if cb || cr {
		id, err := br.bits(3)
		if err != nil {
			return nil, fmt.Errorf("alf_aps_id_chroma: %w", err)
		}
		uses = append(uses, APSUse{Type: APSALF, ID: uint8(id), Via: via})
	}
	if sps.ccalf {
		ccb, err := br.flag()
		if err != nil {
			return nil, fmt.Errorf("alf_cc_cb_enabled_flag: %w", err)
		}
		if ccb {
			id, err := br.bits(3)
			if err != nil {
				return nil, fmt.Errorf("alf_cc_cb_aps_id: %w", err)
			}
			uses = append(uses, APSUse{Type: APSALF, ID: uint8(id), Via: via})
		}
		ccr, err := br.flag()
		if err != nil {
			return nil, fmt.Errorf("alf_cc_cr_enabled_flag: %w", err)
		}
		if ccr {
			id, err := br.bits(3)
			if err != nil {
				return nil, fmt.Errorf("alf_cc_cr_aps_id: %w", err)
			}
			uses = append(uses, APSUse{Type: APSALF, ID: uint8(id), Via: via})
		}
	}
	return uses, nil
}
