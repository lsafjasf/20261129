package vvc

import "fmt"

func parseSPSPartitionFields(br *bitReader, sps *spsInfo) error {
	var err error
	if sps.log2DiffMinQTMinCBIntraLuma, err = br.ue(); err != nil {
		return fmt.Errorf("sps_log2_diff_min_qt_min_cb_intra_slice_luma: %w", err)
	}
	if sps.maxMTTDepthIntraLuma, err = br.ue(); err != nil {
		return fmt.Errorf("sps_max_mtt_hierarchy_depth_intra_slice_luma: %w", err)
	}
	if sps.maxMTTDepthIntraLuma != 0 {
		if sps.log2DiffMaxBTMinQTIntraLuma, err = br.ue(); err != nil {
			return fmt.Errorf("sps_log2_diff_max_bt_min_qt_intra_slice_luma: %w", err)
		}
		if sps.log2DiffMaxTTMinQTIntraLuma, err = br.ue(); err != nil {
			return fmt.Errorf("sps_log2_diff_max_tt_min_qt_intra_slice_luma: %w", err)
		}
	}
	return nil
}

func parseSPSInterPartitionFields(br *bitReader, sps *spsInfo) error {
	var err error
	if sps.log2DiffMinQTMinCBInterLuma, err = br.ue(); err != nil {
		return fmt.Errorf("sps_log2_diff_min_qt_min_cb_inter_slice at bit %d: %w", br.pos, err)
	}
	if sps.maxMTTDepthInterLuma, err = br.ue(); err != nil {
		return fmt.Errorf("sps_max_mtt_hierarchy_depth_inter_slice: %w", err)
	}
	if sps.maxMTTDepthInterLuma != 0 {
		if sps.log2DiffMaxBTMinQTInterLuma, err = br.ue(); err != nil {
			return fmt.Errorf("sps_log2_diff_max_bt_min_qt_inter_slice: %w", err)
		}
		if sps.log2DiffMaxTTMinQTInterLuma, err = br.ue(); err != nil {
			return fmt.Errorf("sps_log2_diff_max_tt_min_qt_inter_slice: %w", err)
		}
	}
	return nil
}

func parseRefPicListStruct(br *bitReader, sps *spsInfo, listIdx, rplsIdx int) (refPicList, error) {
	var list refPicList
	n, err := br.ue()
	if err != nil {
		return list, fmt.Errorf("num_ref_entries: %w", err)
	}
	list.numEntries = int(n)
	list.entries = make([]refPicEntry, n)
	if sps.longTermRefs && rplsIdx < sps.numRefLists[listIdx] && n > 0 {
		if list.ltrpInHeader, err = br.flag(); err != nil {
			return list, fmt.Errorf("ltrp_in_header_flag: %w", err)
		}
	}
	for i := 0; i < int(n); i++ {
		entry := &list.entries[i]
		if sps.interLayerPred {
			if entry.interLayer, err = br.flag(); err != nil {
				return list, fmt.Errorf("inter_layer_ref_pic_flag[%d]: %w", i, err)
			}
		}
		if entry.interLayer {
			if _, err := br.ue(); err != nil {
				return list, fmt.Errorf("ilrp_idx[%d]: %w", i, err)
			}
			continue
		}
		entry.longTerm = true
		if sps.longTermRefs {
			if entry.longTerm, err = br.flag(); err != nil {
				return list, fmt.Errorf("st_ref_pic_flag[%d]: %w", i, err)
			}
		}
		if entry.longTerm {
			abs, err := br.ue()
			if err != nil {
				return list, fmt.Errorf("abs_delta_poc_st[%d]: %w", i, err)
			}
			entry.absPOC = abs
			if !(sps.weightedPred || sps.weightedBipred) || i == 0 {
				entry.absPOC++
			}
			if entry.absPOC > 0 {
				if _, err := br.flag(); err != nil {
					return list, fmt.Errorf("strp_entry_sign_flag[%d]: %w", i, err)
				}
			}
		} else if !list.ltrpInHeader {
			v, err := br.bits(uint(sps.log2POC))
			if err != nil {
				return list, fmt.Errorf("rpls_poc_lsb_lt[%d]: %w", i, err)
			}
			entry.pocLSB = v
		}
	}
	return list, nil
}
