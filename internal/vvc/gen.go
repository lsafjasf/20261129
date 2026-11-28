package vvc

// This file builds the fixed synthetic VVC sample bitstream used for
// testing and demonstration. It contains a 1280x720 sequence with a 2x2
// subpicture grid, 16 tiles (4 per subpicture, yielding entry points),
// and a GOP exercising IDR, CRA+RASL and GDR random-access structures.

// Subpic IDs signalled in the SPS mapping.
var sampleSubpicIDs = []uint32{10, 11, 12, 13}

// treated_as_pic / loop_filter_across per subpicture index.
var sampleTreatedAsPic = []bool{true, true, false, true}
var sampleLoopFilterAcross = []bool{false, false, false, true}

func writeSampleSPS(w *BitWriter) {
	w.U(0, 4) // sps_seq_parameter_set_id
	w.U(0, 4) // sps_video_parameter_set_id
	w.U(0, 3) // sps_max_sublayers_minus1
	w.U(1, 2) // sps_chroma_format_idc = 4:2:0
	w.U(2, 2) // sps_log2_ctu_size_minus5 -> CTU 128
	w.U1(0)   // sps_ptl_dpb_hrd_params_present_flag
	w.U1(1)   // sps_gdr_enabled_flag
	w.U1(0)   // sps_ref_pic_resampling_enabled_flag
	w.UE(1280)
	w.UE(720)
	w.U1(0) // sps_conformance_window_flag
	w.U1(1) // sps_subpic_info_present_flag
	w.UE(3) // sps_num_subpics_minus1 -> 4 subpictures
	w.U1(0) // sps_independent_subpics_flag
	w.U1(1) // sps_subpic_same_size_flag
	// 2x2 grid of 5x3-CTB subpictures on a 10x6-CTB picture.
	// x: u(4) (CeilLog2(10)), y/w/h: u(4)/u(3) per syntax conditions.
	subX := []uint32{0, 5, 0, 5}
	subY := []uint32{0, 0, 3, 3}
	for i := 0; i < 4; i++ {
		if i > 0 {
			w.U(subX[i], 4) // sps_subpic_ctu_top_left_x
			w.U(subY[i], 3) // sps_subpic_ctu_top_left_y
		}
		if i < 3 {
			w.U(4, 4) // sps_subpic_width_minus1  -> 5 CTBs
			w.U(2, 3) // sps_subpic_height_minus1 -> 3 CTBs
		}
		if sampleTreatedAsPic[i] {
			w.U1(1)
		} else {
			w.U1(0)
		}
		if sampleLoopFilterAcross[i] {
			w.U1(1)
		} else {
			w.U1(0)
		}
	}
	w.UE(7) // sps_subpic_id_len_minus1 -> 8-bit ids
	w.U1(1) // sps_subpic_id_mapping_explicitly_signalled_flag
	w.U1(1) // sps_subpic_id_mapping_present_flag
	for _, id := range sampleSubpicIDs {
		w.U(id, 8)
	}
	w.UE(0)   // sps_bitdepth_minus8
	w.U1(0)   // sps_entropy_coding_sync_enabled_flag (no WPP)
	w.U1(1)   // sps_entry_point_offsets_present_flag
	w.U(4, 4) // sps_log2_max_pic_order_cnt_lsb_minus4 -> 8 bits
	w.U1(0)   // sps_poc_msb_cycle_flag
	w.U(0, 2) // sps_num_extra_sh_bits_bytes
	w.U(0, 2) // sps_num_extra_ph_bits_bytes
	w.U1(0)   // sps_sublayer_dpb_params_flag
	w.U1(0)   // sps_long_term_ref_pics_flag
	w.U1(0)   // sps_inter_layer_prediction_enabled_flag
	w.U1(0)   // sps_idr_rpl_present_flag
	w.U1(1)   // sps_rpl1_same_as_rpl0_flag
	w.UE(1)   // sps_num_ref_pic_lists[0]
	// ref_pic_list_struct(0,0): one short-term ref, delta -1.
	w.UE(1) // num_ref_entries
	w.UE(1) // abs_delta_poc_st
	w.U1(1) // strp_entry_sign_flag -> negative
	w.WriteRBSPTrailing()
}

func writeSamplePPS(w *BitWriter) {
	w.UE(0) // pps_pic_parameter_set_id
	w.UE(0) // pps_seq_parameter_set_id
	w.U1(0) // pps_mixed_nalu_types_in_pic_flag
	w.UE(1280)
	w.UE(720)
	w.U1(0)                                    // pps_conformance_window_flag
	w.U1(0)                                    // pps_scaling_window_explicit_signalling_flag
	w.U1(0)                                    // pps_output_flag_present_flag
	w.U1(0)                                    // pps_no_pic_partition_flag
	w.U1(0)                                    // pps_subpic_id_mapping_present_flag (use SPS mapping)
	w.U(2, 2)                                  // pps_log2_ctu_size_minus5
	w.UE(3)                                    // pps_num_exp_tile_columns_minus1
	w.UE(3)                                    // pps_num_exp_tile_rows_minus1
	for _, wm1 := range []uint32{2, 1, 2, 1} { // widths 3,2,3,2
		w.UE(wm1)
	}
	for _, hm1 := range []uint32{1, 0, 1, 0} { // heights 2,1,2,1
		w.UE(hm1)
	}
	w.U1(0) // pps_loop_filter_across_tiles_enabled_flag
	w.U1(1) // pps_rect_slice_flag
	w.U1(1) // pps_single_slice_per_subpic_flag
	w.U1(0) // pps_loop_filter_across_slices_enabled_flag
	w.WriteRBSPTrailing()
}

type samplePic struct {
	nalType        uint32
	poc            uint32
	gdrOrIrap      bool
	gdr            bool
	inter          bool
	recoveryPOCcnt uint32
	sliceType      uint32
	rplDelta       int32 // 0: reference SPS RPL; otherwise explicit RPL in PH
}

func writeSamplePH(w *BitWriter, p samplePic) {
	if p.gdrOrIrap {
		w.U1(1)
	} else {
		w.U1(0)
	}
	w.U1(0) // ph_non_ref_pic_flag
	if p.gdrOrIrap {
		if p.gdr {
			w.U1(1)
		} else {
			w.U1(0)
		}
	}
	if p.inter {
		w.U1(1) // ph_inter_slice_allowed_flag
		w.U1(1) // ph_intra_slice_allowed_flag
	} else {
		w.U1(0)
	}
	w.UE(0) // ph_pic_parameter_set_id
	w.U(p.poc, 8)
	if p.gdr {
		w.UE(p.recoveryPOCcnt)
	}
	if p.inter {
		if p.rplDelta == 0 {
			w.U1(1) // rpl_sps_flag[0] (single RPL in SPS, no rpl_idx)
		} else {
			w.U1(0) // rpl_sps_flag[0]: explicit ref_pic_list_struct follows
			w.UE(1) // num_ref_entries
			abs := p.rplDelta
			if abs < 0 {
				abs = -abs
			}
			w.UE(uint32(abs)) // abs_delta_poc_st
			if p.rplDelta < 0 {
				w.U1(1) // strp_entry_sign_flag
			} else {
				w.U1(0)
			}
		}
	}
	w.WriteRBSPTrailing()
}

func writeSampleSlice(w *BitWriter, p samplePic, subpicIdx int) {
	w.U1(0) // sh_picture_header_in_slice_header_flag
	w.U(sampleSubpicIDs[subpicIdx], 8)
	w.UE(p.sliceType)
	if p.nalType == NalIDRWRADL || p.nalType == NalIDRNLP || p.nalType == NalCRA {
		w.U1(0) // sh_no_output_of_prior_pics_flag
	}
	if p.sliceType != SliceI {
		w.U1(0) // num_ref_idx_active_override_flag
	}
	w.SE(0) // sh_slice_qp_delta
	// Entry points: 4 tiles per subpicture -> 3 entry points.
	w.UE(3)  // sh_num_entry_points_minus1
	w.UE(15) // sh_offset_len_minus1 -> 16-bit offsets
	base := uint32(100 + 10*subpicIdx)
	for i := uint32(0); i < 3; i++ {
		w.U(base+uint32(150)*i, 16)
	}
	w.WriteRBSPTrailing()
}

// sampleGOP returns the fixed picture sequence of the sample stream.
func sampleGOP() []samplePic {
	return []samplePic{
		{NalIDRWRADL, 0, true, false, false, 0, SliceI, 0},
		{NalTRAIL, 1, false, false, true, 0, SliceP, 0},
		{NalTRAIL, 2, false, false, true, 0, SliceP, 0},
		{NalCRA, 3, true, false, false, 0, SliceI, 0},
		{NalRASL, 4, false, false, true, 0, SliceP, 0},
		{NalGDR, 5, true, true, true, 2, SliceP, -2}, // refs POC 3 (CRA), skips RASL
		{NalTRAIL, 6, false, false, true, 0, SliceP, 0},
		{NalTRAIL, 7, false, false, true, 0, SliceP, 0},
		{NalTRAIL, 8, false, false, true, 0, SliceP, 0},
	}
}

// GenerateSample builds the fixed sample VVC bitstream (Annex B).
func GenerateSample() []byte {
	var out []byte
	// Minimal placeholder VPS (content not parsed by this tool).
	out = append(out, MarshalNAL(NalVPS, 1, []byte{0x01, 0xff, 0xf8})...)
	w := &BitWriter{}
	writeSampleSPS(w)
	out = append(out, MarshalNAL(NalSPS, 1, w.Bytes())...)
	w = &BitWriter{}
	writeSamplePPS(w)
	out = append(out, MarshalNAL(NalPPS, 1, w.Bytes())...)
	for _, p := range sampleGOP() {
		w = &BitWriter{}
		writeSamplePH(w, p)
		out = append(out, MarshalNAL(NalPH, 1, w.Bytes())...)
		for s := 0; s < 4; s++ {
			w = &BitWriter{}
			writeSampleSlice(w, p, s)
			out = append(out, MarshalNAL(p.nalType, 1, w.Bytes())...)
		}
	}
	return out
}
