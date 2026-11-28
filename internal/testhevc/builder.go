package testhevc

import (
	"fmt"

	"mcts/hevc"
)

type Params struct {
	Width      uint32
	Height     uint32
	TileCols   uint32
	TileRows   uint32
	Uniform    bool
	LoopAcross bool
}

func SPS(p Params) []byte {
	var w hevc.BitWriter
	w.WriteBits(0, 4) // sps_video_parameter_set_id
	w.WriteBits(0, 3) // sps_max_sub_layers_minus1
	w.WriteBit(true)  // sps_temporal_id_nesting_flag
	writeProfileTierLevel(&w)
	w.WriteUE(0) // sps_seq_parameter_set_id
	w.WriteUE(1) // chroma_format_idc 4:2:0
	w.WriteUE(p.Width)
	w.WriteUE(p.Height)
	w.WriteBit(false) // conformance_window_flag
	w.WriteUE(0)      // bit_depth_luma_minus8
	w.WriteUE(0)      // bit_depth_chroma_minus8
	w.WriteUE(4)      // log2_max_pic_order_cnt_lsb_minus4
	w.WriteBit(true)  // sps_sub_layer_ordering_info_present_flag
	w.WriteUE(0)
	w.WriteUE(0)
	w.WriteUE(0)
	w.WriteUE(0) // log2_min_luma_coding_block_size_minus3 -> 3
	w.WriteUE(3) // log2_diff_max_min_luma_coding_block_size -> CTB 64
	w.WriteUE(0)
	w.WriteUE(2)
	w.WriteUE(0)
	w.WriteUE(0)
	w.WriteBit(false) // scaling_list_enabled_flag
	w.WriteBit(false) // amp_enabled_flag
	w.WriteBit(false) // sample_adaptive_offset_enabled_flag
	w.WriteBit(false) // pcm_enabled_flag
	w.WriteUE(0)      // num_short_term_ref_pic_sets
	w.WriteBit(false) // long_term_ref_pics_present_flag
	w.WriteBit(false) // sps_temporal_mvp_enabled_flag
	w.WriteBit(true)  // strong_intra_smoothing_enabled_flag
	w.WriteBit(false) // vui_parameters_present_flag
	w.WriteByteAlignment()
	return w.Bytes()
}

func PPS(p Params) []byte {
	var w hevc.BitWriter
	w.WriteUE(0)      // pps_pic_parameter_set_id
	w.WriteUE(0)      // pps_seq_parameter_set_id
	w.WriteBit(false) // dependent_slice_segments_enabled_flag
	w.WriteBit(false) // output_flag_present_flag
	w.WriteBits(0, 3) // num_extra_slice_header_bits
	w.WriteBit(false) // sign_data_hiding_enabled_flag
	w.WriteBit(false) // cabac_init_present_flag
	w.WriteUE(0)
	w.WriteUE(0)
	w.WriteSE(0)
	w.WriteBit(false) // constrained_intra_pred_flag
	w.WriteBit(false) // transform_skip_enabled_flag
	w.WriteBit(false) // cu_qp_delta_enabled_flag
	w.WriteSE(0)
	w.WriteSE(0)
	w.WriteBit(false) // pps_slice_chroma_qp_offsets_present_flag
	w.WriteBit(false) // weighted_pred_flag
	w.WriteBit(false) // weighted_bipred_flag
	w.WriteBit(false) // transquant_bypass_enabled_flag
	if p.TileCols <= 1 && p.TileRows <= 1 {
		w.WriteBit(false) // tiles_enabled_flag
		w.WriteBit(false) // entropy_coding_sync_enabled_flag
	} else {
		w.WriteBit(true)
		w.WriteBit(false) // entropy_coding_sync_enabled_flag
		w.WriteUE(p.TileCols - 1)
		w.WriteUE(p.TileRows - 1)
		w.WriteBit(p.Uniform)
		if !p.Uniform {
			panic("testhevc: only uniform tile grids are generated")
		}
		w.WriteBit(p.LoopAcross)
	}
	w.WriteBit(false) // pps_loop_filter_across_slices_enabled_flag
	w.WriteBit(false) // deblocking_filter_control_present_flag
	w.WriteBit(false) // pps_scaling_list_data_present_flag
	w.WriteBit(false) // lists_modification_present_flag
	w.WriteUE(0)      // log2_parallel_merge_level_minus2
	w.WriteBit(false) // slice_segment_header_extension_present_flag
	w.WriteBit(false) // pps_extension_present_flag
	w.WriteByteAlignment()
	return w.Bytes()
}

func Slice(first bool, address uint32, ctbCount uint32) []byte {
	return SliceForType(first, address, ctbCount, hevc.NALIDRNLP, 0)
}

func SliceForType(first bool, address uint32, ctbCount uint32, nalType uint8, poc uint32) []byte {
	var w hevc.BitWriter
	w.WriteBit(first)
	if nalType >= hevc.NALBLAWLP && nalType <= 23 {
		w.WriteBit(false) // no_output_of_prior_pics_flag
	}
	w.WriteUE(0) // slice_pic_parameter_set_id
	if !first {
		bits := 0
		for x := ctbCount - 1; x > 0; x >>= 1 {
			bits++
		}
		w.WriteBits(uint64(address), bits)
	}
	w.WriteUE(2) // slice_type = I
	if nalType != hevc.NALIDRNLP && nalType != hevc.NALIDRWRADL {
		w.WriteBits(uint64(poc), 8) // slice_pic_order_cnt_lsb
		w.WriteBit(false)           // short_term_ref_pic_set_sps_flag
		w.WriteUE(0)                // num_negative_pics
		w.WriteUE(0)                // num_positive_pics
	}
	w.WriteSE(0) // slice_qp_delta
	w.WriteUE(0) // num_entry_point_offsets
	w.WriteByteAlignment()
	w.WriteBits(0x80, 8) // opaque slice_segment_data
	return w.Bytes()
}

func NAL(typ uint8, rbsp []byte) []byte {
	return hevc.MakeNAL(hevc.NALHeader{Type: typ, TemporalID: 1}, rbsp)
}

func writeProfileTierLevel(w *hevc.BitWriter) {
	w.WriteBits(0, 2) // profile_space
	w.WriteBit(false) // tier
	w.WriteBits(1, 5) // profile_idc
	w.WriteBits(0, 32)
	w.WriteBits(0, 4)
	w.WriteBits(0, 44)
	w.WriteBits(120, 8) // level_idc
}

func MCTSTileSet(tile uint32) []byte {
	return MCTSTileRect(tile, tile)
}

func MCTSTileRect(topLeft, bottomRight uint32) []byte {
	var w hevc.BitWriter
	w.WriteBit(true)  // mc_all_tiles_exact_sample_value_match_flag
	w.WriteBit(false) // each_tile_one_tile_set_flag
	w.WriteBit(false) // limited_tile_set_display_flag
	w.WriteUE(0)      // num_sets_in_message_minus1
	w.WriteUE(7)      // mcts_id
	w.WriteUE(0)      // num_tile_rects_in_set_minus1
	w.WriteUE(topLeft)
	w.WriteUE(bottomRight)
	w.WriteBit(false) // mcts_tier_level_idc_present_flag
	return w.Bytes()
}

func SEI(payloadType int, payload []byte) []byte {
	var rbsp []byte
	rbsp = appendSEIValue(rbsp, payloadType)
	rbsp = appendSEIValue(rbsp, len(payload))
	rbsp = append(rbsp, payload...)
	rbsp = append(rbsp, 0x80)
	return NAL(hevc.NALPrefixSEI, rbsp)
}

func appendSEIValue(dst []byte, v int) []byte {
	for v >= 255 {
		dst = append(dst, 0xff)
		v -= 255
	}
	return append(dst, byte(v))
}

func ExtractionInfo(vps, sps, pps []byte) []byte {
	var w hevc.BitWriter
	w.WriteUE(0) // num_info_sets_minus1
	w.WriteUE(0) // num_mcts_sets_minus1
	w.WriteUE(0) // num_mcts_in_set_minus1
	w.WriteUE(0) // idx_of_mcts_in_set
	w.WriteBit(false)
	w.WriteUE(0)
	w.WriteUE(uint32(len(vps)))
	w.WriteUE(0)
	w.WriteUE(uint32(len(sps)))
	w.WriteUE(0)
	w.WriteBits(1, 3)
	w.WriteUE(uint32(len(pps)))
	for w.BitLen()%8 != 0 {
		w.WriteBit(false)
	}
	var out []byte
	out = append(out, w.Bytes()...)
	out = append(out, vps...)
	out = append(out, sps...)
	out = append(out, pps...)
	return out
}

func Stream(nals ...[]byte) []byte {
	var out []byte
	for _, nal := range nals {
		out = hevc.AppendAnnexB(out, nal)
	}
	return out
}

func ValidateSPS(rbsp []byte) error {
	s, err := hevc.ParseSPS(rbsp)
	if err != nil {
		return err
	}
	if s.PicSizeInCtbsY == 0 {
		return fmt.Errorf("zero CTBs")
	}
	return nil
}
