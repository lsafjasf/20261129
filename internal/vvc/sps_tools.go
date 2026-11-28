package vvc

import "fmt"

func parseSPSPartitionAndTools(br *bitReader, sps *spsInfo) (*spsInfo, error) {
	var err error
	v, err := br.ue()
	if err != nil {
		return nil, fmt.Errorf("sps_log2_min_luma_coding_block_size_minus2: %w", err)
	}
	sps.log2MinCB = uint8(v + 2)
	if sps.partitionOverride, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_partition_constraints_override_enabled_flag: %w", err)
	}
	if err := parseSPSPartitionFields(br, sps); err != nil {
		return nil, err
	}
	if sps.chromaFormat != 0 {
		if sps.dualTreeIntra, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_qtbtt_dual_tree_intra_flag: %w", err)
		}
	}
	if sps.dualTreeIntra {
		if sps.log2DiffMinQTMinCBIntraChroma, err = br.ue(); err != nil {
			return nil, fmt.Errorf("sps_log2_diff_min_qt_min_cb_intra_slice_chroma: %w", err)
		}
		if sps.maxMTTDepthIntraChroma, err = br.ue(); err != nil {
			return nil, fmt.Errorf("sps_max_mtt_hierarchy_depth_intra_slice_chroma: %w", err)
		}
		if sps.maxMTTDepthIntraChroma != 0 {
			if sps.log2DiffMaxBTMinQTIntraChroma, err = br.ue(); err != nil {
				return nil, fmt.Errorf("sps_log2_diff_max_bt_min_qt_intra_slice_chroma: %w", err)
			}
			if sps.log2DiffMaxTTMinQTIntraChroma, err = br.ue(); err != nil {
				return nil, fmt.Errorf("sps_log2_diff_max_tt_min_qt_intra_slice_chroma: %w", err)
			}
		}
	}
	if err := parseSPSInterPartitionFields(br, sps); err != nil {
		return nil, err
	}
	ctbSize := uint32(1) << sps.log2CTU
	maxTransform64 := false
	if ctbSize > 32 {
		if maxTransform64, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_max_luma_transform_size_64_flag: %w", err)
		}
	}
	if sps.transformSkip, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_transform_skip_enabled_flag: %w", err)
	}
	if sps.transformSkip {
		if _, err := br.ue(); err != nil {
			return nil, fmt.Errorf("sps_log2_transform_skip_max_size_minus2: %w", err)
		}
		if _, err := br.flag(); err != nil {
			return nil, fmt.Errorf("sps_bdpcm_enabled_flag: %w", err)
		}
	}
	mts, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_mts_enabled_flag: %w", err)
	}
	if mts {
		if _, err := br.bits(2); err != nil {
			return nil, fmt.Errorf("sps_explicit_mts_flags: %w", err)
		}
	}
	if sps.lfnst, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_lfnst_enabled_flag: %w", err)
	}
	if sps.chromaFormat != 0 {
		if sps.jointCBCR, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_joint_cbcr_enabled_flag: %w", err)
		}
		sameQP, err := br.flag()
		if err != nil {
			return nil, fmt.Errorf("sps_same_qp_table_for_chroma_flag: %w", err)
		}
		numQPTables := 1
		if !sameQP {
			numQPTables = 2
			if sps.jointCBCR {
				numQPTables = 3
			}
		}
		for i := 0; i < numQPTables; i++ {
			if _, err := br.se(); err != nil {
				return nil, fmt.Errorf("sps_qp_table_start_minus26[%d]: %w", i, err)
			}
			points, err := br.ue()
			if err != nil {
				return nil, fmt.Errorf("sps_num_points_in_qp_table_minus1[%d]: %w", i, err)
			}
			for j := uint32(0); j <= points; j++ {
				if _, err := br.ue(); err != nil {
					return nil, fmt.Errorf("sps_delta_qp_in_val_minus1[%d][%d]: %w", i, j, err)
				}
				if _, err := br.ue(); err != nil {
					return nil, fmt.Errorf("sps_delta_qp_diff_val[%d][%d]: %w", i, j, err)
				}
			}
		}
	}
	if sps.sao, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_sao_enabled_flag: %w", err)
	}
	if sps.alf, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_alf_enabled_flag: %w", err)
	}
	if sps.alf && sps.chromaFormat != 0 {
		if sps.ccalf, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_ccalf_enabled_flag: %w", err)
		}
	}
	if sps.lmcs, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_lmcs_enabled_flag: %w", err)
	}
	if sps.weightedPred, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_weighted_pred_flag: %w", err)
	}
	if sps.weightedBipred, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_weighted_bipred_flag: %w", err)
	}
	if sps.longTermRefs, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_long_term_ref_pics_flag: %w", err)
	}
	if sps.vpsID > 0 {
		if sps.interLayerPred, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_inter_layer_prediction_enabled_flag: %w", err)
		}
	}
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("sps_idr_rpl_present_flag: %w", err)
	}
	rpl1Same, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_rpl1_same_as_rpl0_flag: %w", err)
	}
	numLists := 2
	if rpl1Same {
		numLists = 1
	}
	for i := 0; i < numLists; i++ {
		n, err := br.ue()
		if err != nil {
			return nil, fmt.Errorf("sps_num_ref_pic_lists[%d]: %w", i, err)
		}
		sps.numRefLists[i] = int(n)
		sps.refLists[i] = make([]refPicList, n)
		for j := 0; j < int(n); j++ {
			list, err := parseRefPicListStruct(br, sps, i, j)
			if err != nil {
				return nil, fmt.Errorf("ref_pic_list_struct[%d][%d]: %w", i, j, err)
			}
			sps.refLists[i][j] = list
		}
	}
	if rpl1Same {
		sps.numRefLists[1] = sps.numRefLists[0]
		sps.refLists[1] = append([]refPicList(nil), sps.refLists[0]...)
	}
	if sps.refWraparound, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_ref_wraparound_enabled_flag: %w", err)
	}
	if sps.temporalMVP, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_temporal_mvp_enabled_flag: %w", err)
	}
	if sps.temporalMVP {
		if sps.sbtMVP, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_sbtmvp_enabled_flag: %w", err)
		}
	}
	if sps.amvr, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_amvr_enabled_flag: %w", err)
	}
	if sps.bdof, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_bdof_enabled_flag: %w", err)
	}
	if sps.bdof {
		if sps.bdofControlPH, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_bdof_control_present_in_ph_flag: %w", err)
		}
	}
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("sps_smvd_enabled_flag: %w", err)
	}
	if sps.dmvr, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_dmvr_enabled_flag: %w", err)
	}
	if sps.dmvr {
		if sps.dmvrControlPH, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_dmvr_control_present_in_ph_flag: %w", err)
		}
	}
	mmvd, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_mmvd_enabled_flag: %w", err)
	}
	if mmvd {
		if sps.mmvdFullPelOnly, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_mmvd_fullpel_only_enabled_flag: %w", err)
		}
	}
	sixMinus, err := br.ue()
	if err != nil {
		return nil, fmt.Errorf("sps_six_minus_max_num_merge_cand: %w", err)
	}
	maxMerge := 6 - int(sixMinus)
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("sps_sbt_enabled_flag: %w", err)
	}
	affine, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_affine_enabled_flag: %w", err)
	}
	if affine {
		if _, err := br.ue(); err != nil {
			return nil, fmt.Errorf("sps_five_minus_max_num_subblock_merge_cand: %w", err)
		}
		if _, err := br.flag(); err != nil {
			return nil, fmt.Errorf("sps_6param_affine_enabled_flag: %w", err)
		}
		if sps.amvr {
			if _, err := br.flag(); err != nil {
				return nil, fmt.Errorf("sps_affine_amvr_enabled_flag: %w", err)
			}
		}
		if sps.affineProf, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_affine_prof_enabled_flag: %w", err)
		}
		if sps.affineProf {
			if sps.profControlPH, err = br.flag(); err != nil {
				return nil, fmt.Errorf("sps_prof_control_present_in_ph_flag: %w", err)
			}
		}
	}
	if _, err := br.bits(2); err != nil {
		return nil, fmt.Errorf("sps_bcw_ciip_enabled_flags: %w", err)
	}
	if maxMerge >= 2 {
		gpm, err := br.flag()
		if err != nil {
			return nil, fmt.Errorf("sps_gpm_enabled_flag: %w", err)
		}
		if gpm && maxMerge >= 3 {
			if _, err := br.ue(); err != nil {
				return nil, fmt.Errorf("sps_max_num_merge_cand_minus_max_num_gpm_cand: %w", err)
			}
		}
	}
	if _, err := br.ue(); err != nil {
		return nil, fmt.Errorf("sps_log2_parallel_merge_level_minus2: %w", err)
	}
	if err := br.skip(3); err != nil {
		return nil, fmt.Errorf("sps_isp_mrl_mip_flags: %w", err)
	}
	if sps.chromaFormat != 0 {
		if _, err := br.flag(); err != nil {
			return nil, fmt.Errorf("sps_cclm_enabled_flag: %w", err)
		}
	}
	if sps.chromaFormat == 1 {
		if err := br.skip(2); err != nil {
			return nil, fmt.Errorf("sps_chroma_collocated_flags: %w", err)
		}
	}
	palette, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_palette_enabled_flag: %w", err)
	}
	act := false
	if sps.chromaFormat == 3 && !maxTransform64 {
		if act, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_act_enabled_flag: %w", err)
		}
	}
	if sps.transformSkip || palette {
		if _, err := br.ue(); err != nil {
			return nil, fmt.Errorf("sps_min_qp_prime_ts: %w", err)
		}
	}
	ibc, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_ibc_enabled_flag: %w", err)
	}
	if ibc {
		if _, err := br.ue(); err != nil {
			return nil, fmt.Errorf("sps_six_minus_max_num_ibc_merge_cand: %w", err)
		}
	}
	ladf, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_ladf_enabled_flag: %w", err)
	}
	if ladf {
		n, err := br.bits(2)
		if err != nil {
			return nil, fmt.Errorf("sps_num_ladf_intervals_minus2: %w", err)
		}
		if _, err := br.se(); err != nil {
			return nil, fmt.Errorf("sps_ladf_lowest_interval_qp_offset: %w", err)
		}
		for i := uint32(0); i < n+1; i++ {
			if _, err := br.se(); err != nil {
				return nil, fmt.Errorf("sps_ladf_qp_offset[%d]: %w", i, err)
			}
			if _, err := br.ue(); err != nil {
				return nil, fmt.Errorf("sps_ladf_delta_threshold_minus1[%d]: %w", i, err)
			}
		}
	}
	if sps.explicitScaling, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_explicit_scaling_list_enabled_flag: %w", err)
	}
	if sps.lfnst && sps.explicitScaling {
		if _, err := br.flag(); err != nil {
			return nil, fmt.Errorf("sps_scaling_matrix_for_lfnst_disabled_flag: %w", err)
		}
	}
	if act && sps.explicitScaling {
		disabled, err := br.flag()
		if err != nil {
			return nil, fmt.Errorf("sps_scaling_matrix_for_alternative_colour_space_disabled_flag: %w", err)
		}
		if disabled {
			if _, err := br.flag(); err != nil {
				return nil, fmt.Errorf("sps_scaling_matrix_designated_colour_space_flag: %w", err)
			}
		}
	}
	if err := br.skip(2); err != nil {
		return nil, fmt.Errorf("sps_dep_quant_and_sign_data_hiding_flags: %w", err)
	}
	if sps.virtualBoundariesEnabled, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_virtual_boundaries_enabled_flag: %w", err)
	}
	if sps.virtualBoundariesEnabled {
		if sps.virtualBoundariesPresent, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_virtual_boundaries_present_flag: %w", err)
		}
		if sps.virtualBoundariesPresent {
			n, err := br.ue()
			if err != nil {
				return nil, fmt.Errorf("sps_num_ver_virtual_boundaries: %w", err)
			}
			for i := uint32(0); i < n; i++ {
				if _, err := br.ue(); err != nil {
					return nil, fmt.Errorf("sps_virtual_boundary_pos_x_minus1[%d]: %w", i, err)
				}
			}
			n, err = br.ue()
			if err != nil {
				return nil, fmt.Errorf("sps_num_hor_virtual_boundaries: %w", err)
			}
			for i := uint32(0); i < n; i++ {
				if _, err := br.ue(); err != nil {
					return nil, fmt.Errorf("sps_virtual_boundary_pos_y_minus1[%d]: %w", i, err)
				}
			}
		}
	}
	return sps, nil
}
