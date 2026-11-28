package vvc

import "fmt"

func parsePHAfterAdaptationRefs(br *bitReader, ph *pictureHeaderInfo, sps *spsInfo, pps *ppsInfo) error {
	var err error
	if sps.virtualBoundariesEnabled && !sps.virtualBoundariesPresent {
		present, err := br.flag()
		if err != nil {
			return fmt.Errorf("ph_virtual_boundaries_present_flag: %w", err)
		}
		if present {
			n, err := br.ue()
			if err != nil {
				return fmt.Errorf("ph_num_ver_virtual_boundaries: %w", err)
			}
			for i := uint32(0); i < n; i++ {
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_virtual_boundary_pos_x_minus1: %w", err)
				}
			}
			n, err = br.ue()
			if err != nil {
				return fmt.Errorf("ph_num_hor_virtual_boundaries: %w", err)
			}
			for i := uint32(0); i < n; i++ {
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_virtual_boundary_pos_y_minus1: %w", err)
				}
			}
		}
	}
	if ppsOutput(pps) && !ph.nonRef {
		if _, err := br.flag(); err != nil {
			return fmt.Errorf("ph_pic_output_flag: %w", err)
		}
	}
	if pps.rplInfoInPH {
		ph.refLists, err = parseRefPicLists(br, sps, pps)
		if err != nil {
			return err
		}
	}
	partitionOverride := false
	if sps.partitionOverride {
		if partitionOverride, err = br.flag(); err != nil {
			return fmt.Errorf("ph_partition_constraints_override_flag: %w", err)
		}
	}
	if ph.intraAllowed {
		maxMTTIntra := int(sps.maxMTTDepthIntraLuma)
		if partitionOverride {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("ph_log2_diff_min_qt_min_cb_intra_slice_luma: %w", err)
			}
			w, err := br.ue()
			if err != nil {
				return fmt.Errorf("ph_max_mtt_hierarchy_depth_intra_slice_luma: %w", err)
			}
			maxMTTIntra = int(w)
			if maxMTTIntra != 0 {
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_log2_diff_max_bt_min_qt_intra_slice_luma: %w", err)
				}
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_log2_diff_max_tt_min_qt_intra_slice_luma: %w", err)
				}
			}
			if sps.dualTreeIntra {
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_log2_diff_min_qt_min_cb_intra_slice_chroma: %w", err)
				}
				w, err := br.ue()
				if err != nil {
					return fmt.Errorf("ph_max_mtt_hierarchy_depth_intra_slice_chroma: %w", err)
				}
				if w != 0 {
					if _, err := br.ue(); err != nil {
						return fmt.Errorf("ph_log2_diff_max_bt_min_qt_intra_slice_chroma: %w", err)
					}
					if _, err := br.ue(); err != nil {
						return fmt.Errorf("ph_log2_diff_max_tt_min_qt_intra_slice_chroma: %w", err)
					}
				}
			}
		}
		if pps.cuQPDelta {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("ph_cu_qp_delta_subdiv_intra_slice: %w", err)
			}
		}
		if pps.cuChromaQPList {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("ph_cu_chroma_qp_offset_subdiv_intra_slice: %w", err)
			}
		}
	}
	if ph.interAllowed {
		maxMTTInter := int(sps.maxMTTDepthInterLuma)
		if partitionOverride {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("ph_log2_diff_min_qt_min_cb_inter_slice: %w", err)
			}
			v, err := br.ue()
			if err != nil {
				return fmt.Errorf("ph_max_mtt_hierarchy_depth_inter_slice: %w", err)
			}
			maxMTTInter = int(v)
			if maxMTTInter != 0 {
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_log2_diff_max_bt_min_qt_inter_slice: %w", err)
				}
				if _, err := br.ue(); err != nil {
					return fmt.Errorf("ph_log2_diff_max_tt_min_qt_inter_slice: %w", err)
				}
			}
		}
		if pps.cuQPDelta {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("ph_cu_qp_delta_subdiv_inter_slice: %w", err)
			}
		}
		if pps.cuChromaQPList {
			if _, err := br.ue(); err != nil {
				return fmt.Errorf("ph_cu_chroma_qp_offset_subdiv_inter_slice: %w", err)
			}
		}
		if sps.temporalMVP {
			tmvp, err := br.flag()
			if err != nil {
				return fmt.Errorf("ph_temporal_mvp_enabled_flag: %w", err)
			}
			if tmvp && pps.rplInfoInPH {
				collocatedL0 := true
				if ph.refLists[1].numEntries > 0 {
					if collocatedL0, err = br.flag(); err != nil {
						return fmt.Errorf("ph_collocated_from_l0_flag: %w", err)
					}
				}
				idx := 0
				if !collocatedL0 {
					idx = 1
				}
				if ph.refLists[idx].numEntries > 1 {
					if _, err := br.ue(); err != nil {
						return fmt.Errorf("ph_collocated_ref_idx: %w", err)
					}
				}
			}
		}
		if sps.mmvdFullPelOnly {
			if _, err := br.flag(); err != nil {
				return fmt.Errorf("ph_mmvd_fullpel_only_flag: %w", err)
			}
		}
		if !pps.rplInfoInPH || ph.refLists[1].numEntries > 0 {
			if _, err := br.flag(); err != nil {
				return fmt.Errorf("ph_mvd_l1_zero_flag: %w", err)
			}
			if sps.bdofControlPH {
				if _, err := br.flag(); err != nil {
					return fmt.Errorf("ph_bdof_disabled_flag: %w", err)
				}
			}
			if sps.dmvrControlPH {
				if _, err := br.flag(); err != nil {
					return fmt.Errorf("ph_dmvr_disabled_flag: %w", err)
				}
			}
		}
		if sps.profControlPH {
			if _, err := br.flag(); err != nil {
				return fmt.Errorf("ph_prof_disabled_flag: %w", err)
			}
		}
		if (pps.weightedPred || pps.weightedBipred) && pps.wpInfoInPH {
			if err := parsePredWeightTable(br, sps, pps, ph.refLists, [2]int{}); err != nil {
				return err
			}
		}
	}
	if pps.qpDeltaInfoInPH {
		if _, err := br.se(); err != nil {
			return fmt.Errorf("ph_qp_delta: %w", err)
		}
	}
	if sps.jointCBCR {
		if _, err := br.flag(); err != nil {
			return fmt.Errorf("ph_joint_cbcr_sign_flag: %w", err)
		}
	}
	if sps.sao && pps.saoInfoInPH {
		if _, err := br.flag(); err != nil {
			return fmt.Errorf("ph_sao_luma_enabled_flag: %w", err)
		}
		if sps.chromaFormat != 0 {
			if _, err := br.flag(); err != nil {
				return fmt.Errorf("ph_sao_chroma_enabled_flag: %w", err)
			}
		}
	}
	if pps.dbfInfoInPH {
		present, err := br.flag()
		if err != nil {
			return fmt.Errorf("ph_deblocking_params_present_flag: %w", err)
		}
		if present && !pps.dbfDisabled {
			disabled, err := br.flag()
			if err != nil {
				return fmt.Errorf("ph_deblocking_filter_disabled_flag: %w", err)
			}
			if !disabled {
				count := 2
				if pps.chromaToolOffsets {
					count = 6
				}
				for i := 0; i < count; i++ {
					if _, err := br.se(); err != nil {
						return fmt.Errorf("ph_deblocking_offset: %w", err)
					}
				}
			}
		}
	}
	if pps.pictureHeaderExt {
		n, err := br.ue()
		if err != nil {
			return fmt.Errorf("ph_extension_length: %w", err)
		}
		if err := br.skip(int(n) * 8); err != nil {
			return fmt.Errorf("ph_extension_data: %w", err)
		}
	}
	return nil
}

func ppsOutput(pps *ppsInfo) bool {
	// Only the output flag presence is needed; the value itself is not used here.
	return pps != nil && pps.outputFlagPresent
}
