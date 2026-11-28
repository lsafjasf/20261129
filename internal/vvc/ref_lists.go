package vvc

import "fmt"

func parseRefPicLists(br *bitReader, sps *spsInfo, pps *ppsInfo) ([2]refPicList, error) {
	var out [2]refPicList
	var rplSPS [2]bool
	var rplIdx [2]int
	for i := 0; i < 2; i++ {
		var err error
		if sps.numRefLists[i] > 0 && (i == 0 || pps.rpl1IdxPresent) {
			if rplSPS[i], err = br.flag(); err != nil {
				return out, fmt.Errorf("rpl_sps_flag[%d]: %w", i, err)
			}
		} else if i == 1 && !pps.rpl1IdxPresent && sps.numRefLists[1] > 0 {
			rplSPS[1] = rplSPS[0]
		}
		if rplSPS[i] {
			if sps.numRefLists[i] > 1 && (i == 0 || pps.rpl1IdxPresent) {
				v, err := br.bits(ceilLog2(sps.numRefLists[i]))
				if err != nil {
					return out, fmt.Errorf("rpl_idx[%d]: %w", i, err)
				}
				rplIdx[i] = int(v)
			} else if i == 1 && !pps.rpl1IdxPresent {
				rplIdx[1] = rplIdx[0]
			}
			if rplIdx[i] >= len(sps.refLists[i]) {
				return out, fmt.Errorf("rpl_idx[%d] %d is out of range", i, rplIdx[i])
			}
			out[i] = sps.refLists[i][rplIdx[i]]
		} else {
			list, err := parseRefPicListStruct(br, sps, i, sps.numRefLists[i])
			if err != nil {
				return out, fmt.Errorf("explicit ref_pic_list_struct[%d]: %w", i, err)
			}
			list.ltrpInHeader = sps.longTermRefs && list.numEntries > 0
			out[i] = list
		}
		if err := skipLongTermPOCSyntax(br, sps, &out[i]); err != nil {
			return out, fmt.Errorf("long-term POC syntax[%d]: %w", i, err)
		}
	}
	return out, nil
}

func skipLongTermPOCSyntax(br *bitReader, sps *spsInfo, list *refPicList) error {
	numLTRP := 0
	for _, e := range list.entries {
		if !e.interLayer && !e.longTerm {
			numLTRP++
		}
	}
	for i := 0; i < numLTRP; i++ {
		if list.ltrpInHeader {
			if _, err := br.bits(uint(sps.log2POC)); err != nil {
				return fmt.Errorf("poc_lsb_lt[%d]: %w", i, err)
			}
		}
		present, err := br.flag()
		if err != nil {
			return fmt.Errorf("delta_poc_msb_cycle_present_flag[%d]: %w", i, err)
		}
		if present {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("delta_poc_msb_cycle_lt[%d]: %w", i, err)
			}
		}
	}
	return nil
}

func parsePredWeightTable(br *bitReader, sps *spsInfo, pps *ppsInfo, refLists [2]refPicList, active [2]int) error {
	if _, err := br.ue(); err != nil {
		return fmt.Errorf("luma_log2_weight_denom: %w", err)
	}
	if sps.chromaFormat != 0 {
		if _, err := br.se(); err != nil {
			return fmt.Errorf("delta_chroma_log2_weight_denom: %w", err)
		}
	}
	numL0 := active[0]
	if pps.wpInfoInPH {
		v, err := br.ue()
		if err != nil {
			return fmt.Errorf("num_l0_weights: %w", err)
		}
		numL0 = int(v)
	}
	lumaL0, err := readFlags(br, numL0)
	if err != nil {
		return fmt.Errorf("luma_weight_l0_flag: %w", err)
	}
	var chromaL0 []bool
	if sps.chromaFormat != 0 {
		if chromaL0, err = readFlags(br, numL0); err != nil {
			return fmt.Errorf("chroma_weight_l0_flag: %w", err)
		}
	}
	for i := 0; i < numL0; i++ {
		if lumaL0[i] {
			if _, err := br.se(); err != nil {
				return err
			}
			if _, err := br.se(); err != nil {
				return err
			}
		}
		if i < len(chromaL0) && chromaL0[i] {
			for j := 0; j < 4; j++ {
				if _, err := br.se(); err != nil {
					return err
				}
			}
		}
	}
	numL1 := 0
	if pps.weightedBipred && refLists[1].numEntries > 0 {
		if pps.wpInfoInPH {
			v, err := br.ue()
			if err != nil {
				return fmt.Errorf("num_l1_weights: %w", err)
			}
			numL1 = int(v)
		} else {
			numL1 = active[1]
		}
	}
	lumaL1, err := readFlags(br, numL1)
	if err != nil {
		return fmt.Errorf("luma_weight_l1_flag: %w", err)
	}
	var chromaL1 []bool
	if sps.chromaFormat != 0 {
		if chromaL1, err = readFlags(br, numL1); err != nil {
			return fmt.Errorf("chroma_weight_l1_flag: %w", err)
		}
	}
	for i := 0; i < numL1; i++ {
		if lumaL1[i] {
			if _, err := br.se(); err != nil {
				return err
			}
			if _, err := br.se(); err != nil {
				return err
			}
		}
		if i < len(chromaL1) && chromaL1[i] {
			for j := 0; j < 4; j++ {
				if _, err := br.se(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func readFlags(br *bitReader, n int) ([]bool, error) {
	out := make([]bool, n)
	for i := range out {
		v, err := br.flag()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}
