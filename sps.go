package hevcau

import "fmt"

// SPS contains only the fields needed to derive the slice_segment_address
// width: picture dimensions plus the luma coding-tree block size.
type SPS struct {
	ID                  uint32
	Width               uint32
	Height              uint32
	ChromaFormatIDC     uint32
	SeparateColourPlane bool
	CTBSize             uint32
	PicSizeInCtbsY      uint32
}

func parseSPS(raw []byte) (*SPS, error) {
	if len(raw) < 3 {
		return nil, fmt.Errorf("%w: SPS is too short", errBitstream)
	}
	r := newBitReader(rbspFromEBSP(raw[2:]))

	r.u(4) // sps_video_parameter_set_id
	maxSubLayersMinus1 := r.u(3)
	r.u(1) // sps_temporal_id_nesting_flag
	skipProfileTierLevel(r, true, int(maxSubLayersMinus1))

	seqParameterSetID := r.ue()
	chromaFormatIDC := r.ue()
	separateColourPlane := false
	if chromaFormatIDC == 3 {
		separateColourPlane = r.flag()
	}
	width := r.ue()
	height := r.ue()
	if width == 0 || height == 0 {
		return nil, fmt.Errorf("%w: SPS has a zero picture dimension", errBitstream)
	}
	if r.flag() { // conformance_window_flag
		r.ue()
		r.ue()
		r.ue()
		r.ue()
	}
	r.ue() // bit_depth_luma_minus8
	r.ue() // bit_depth_chroma_minus8
	r.ue() // log2_max_pic_order_cnt_lsb_minus4

	subLayerOrderingInfoPresent := r.flag()
	startLayer := uint64(0)
	if !subLayerOrderingInfoPresent {
		startLayer = maxSubLayersMinus1
	}
	for i := startLayer; i <= maxSubLayersMinus1; i++ {
		r.ue() // sps_max_dec_pic_buffering_minus1
		r.ue() // sps_max_num_reorder_pics
		r.ue() // sps_max_latency_increase_plus1
	}

	log2MinCBMinus3 := r.ue()
	log2DiffMaxMinCB := r.ue()
	if r.error() != nil {
		return nil, r.error()
	}
	ctbLog2 := uint64(log2MinCBMinus3) + 3 + uint64(log2DiffMaxMinCB)
	if ctbLog2 < 4 || ctbLog2 > 6 {
		return nil, fmt.Errorf("%w: unsupported CTB log2 size %d", errBitstream, ctbLog2)
	}
	ctbSize := uint32(1) << ctbLog2
	widthInCtbs := (uint64(width) + uint64(ctbSize) - 1) / uint64(ctbSize)
	heightInCtbs := (uint64(height) + uint64(ctbSize) - 1) / uint64(ctbSize)
	picSize := widthInCtbs * heightInCtbs
	if picSize == 0 || picSize > 0xffffffff {
		return nil, fmt.Errorf("%w: invalid picture size in CTBs", errBitstream)
	}

	return &SPS{
		ID:                  seqParameterSetID,
		Width:               width,
		Height:              height,
		ChromaFormatIDC:     chromaFormatIDC,
		SeparateColourPlane: separateColourPlane,
		CTBSize:             ctbSize,
		PicSizeInCtbsY:      uint32(picSize),
	}, nil
}

func skipProfileTierLevel(r *bitReader, profilePresent bool, maxSubLayersMinus1 int) {
	if profilePresent {
		skipProfileTierFields(r)
	}
	r.u(8) // general_level_idc

	profilePresentFlags := make([]bool, maxSubLayersMinus1)
	levelPresentFlags := make([]bool, maxSubLayersMinus1)
	for i := 0; i < maxSubLayersMinus1; i++ {
		profilePresentFlags[i] = r.flag()
		levelPresentFlags[i] = r.flag()
	}
	if maxSubLayersMinus1 > 0 {
		for i := maxSubLayersMinus1; i < 8; i++ {
			r.u(2) // reserved_zero_2bits
		}
	}
	for i := 0; i < maxSubLayersMinus1; i++ {
		if profilePresentFlags[i] {
			skipProfileTierFields(r)
		}
		if levelPresentFlags[i] {
			r.u(8) // sub_layer_level_idc
		}
	}
}

func skipProfileTierFields(r *bitReader) {
	r.u(2) // profile_space
	r.u(1) // tier_flag
	profileIDC := r.u(5)
	var compatibility [32]bool
	for i := range compatibility {
		compatibility[i] = r.flag()
	}
	r.u(1) // progressive_source_flag
	r.u(1) // interlaced_source_flag
	r.u(1) // non_packed_constraint_flag
	r.u(1) // frame_only_constraint_flag

	if profileIDC >= 4 && profileIDC <= 11 ||
		compatibility[4] || compatibility[5] || compatibility[6] ||
		compatibility[7] || compatibility[8] || compatibility[9] ||
		compatibility[10] || compatibility[11] {
		r.u(9)
		if profileIDC == 5 || compatibility[5] {
			r.u(1) /* general_max_14bit_constraint_flag */
			r.u(33)
		} else {
			r.u(34)
		}
	} else if profileIDC == 2 || compatibility[2] {
		r.u(7)
		r.u(1) /* general_one_picture_only_constraint_flag */
		r.u(35)
	} else {
		r.u(43)
	}

	inbld := profileIDC >= 1 && profileIDC <= 13
	for i := 1; i <= 13; i++ {
		inbld = inbld || compatibility[i]
	}
	r.u(1) // general_inbld_flag or reserved_zero_bit
}
