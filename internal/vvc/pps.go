package vvc

import "fmt"

type ppsInfo struct {
	id                   uint8
	spsID                uint8
	width                uint32
	height               uint32
	noPicPartition       bool
	subpicMapping        bool
	subpicIDs            []uint32
	subPicIDVal          []uint32
	numTileColumns       int
	numTileRows          int
	numTiles             int
	rectSlice            bool
	singleSlicePerSubpic bool
	numSlicesInPic       int
	numSlicesInSubpic    []int
	outputFlagPresent    bool
	rpl1IdxPresent       bool
	weightedPred         bool
	weightedBipred       bool
	cuQPDelta            bool
	cuChromaQPList       bool
	chromaToolOffsets    bool
	dbfControl           bool
	dbfOverride          bool
	dbfDisabled          bool
	dbfInfoInPH          bool
	rplInfoInPH          bool
	saoInfoInPH          bool
	alfInfoInPH          bool
	wpInfoInPH           bool
	qpDeltaInfoInPH      bool
	pictureHeaderExt     bool
	sliceHeaderExt       bool
}

func parsePPSIDs(rbsp []byte) (uint8, uint8, error) {
	br := newBitReader(rbsp)
	id, err := readU8(br, 6)
	if err != nil {
		return 0, 0, fmt.Errorf("pps_pic_parameter_set_id: %w", err)
	}
	spsID, err := readU8(br, 4)
	if err != nil {
		return 0, 0, fmt.Errorf("pps_seq_parameter_set_id: %w", err)
	}
	return id, spsID, nil
}

func parsePPS(rbsp []byte, sps *spsInfo) (*ppsInfo, error) {
	br := newBitReader(rbsp)
	pps := &ppsInfo{}
	var err error
	if pps.id, err = readU8(br, 6); err != nil {
		return nil, fmt.Errorf("pps_pic_parameter_set_id: %w", err)
	}
	if pps.spsID, err = readU8(br, 4); err != nil {
		return nil, fmt.Errorf("pps_seq_parameter_set_id: %w", err)
	}
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("pps_mixed_nalu_types_in_pic_flag: %w", err)
	}
	if pps.width, err = br.ue(); err != nil {
		return nil, fmt.Errorf("pps_pic_width_in_luma_samples: %w", err)
	}
	if pps.height, err = br.ue(); err != nil {
		return nil, fmt.Errorf("pps_pic_height_in_luma_samples: %w", err)
	}
	confWin, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("pps_conformance_window_flag: %w", err)
	}
	if confWin {
		for i := 0; i < 4; i++ {
			if _, err := br.ue(); err != nil {
				return nil, fmt.Errorf("pps_conformance_window: %w", err)
			}
		}
	}
	scalingWin, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("pps_scaling_window_explicit_signalling_flag: %w", err)
	}
	if scalingWin {
		for i := 0; i < 4; i++ {
			if _, err := br.se(); err != nil {
				return nil, fmt.Errorf("pps_scaling_window: %w", err)
			}
		}
	}
	if pps.outputFlagPresent, err = br.flag(); err != nil {
		return nil, fmt.Errorf("pps_output_flag_present_flag: %w", err)
	}
	if pps.noPicPartition, err = br.flag(); err != nil {
		return nil, fmt.Errorf("pps_no_pic_partition_flag: %w", err)
	}
	if pps.subpicMapping, err = br.flag(); err != nil {
		return nil, fmt.Errorf("pps_subpic_id_mapping_present_flag: %w", err)
	}
	if err := parsePPSSubpics(br, pps, sps); err != nil {
		return nil, err
	}
	if err := parsePPSTilesAndSlices(br, pps, sps); err != nil {
		return nil, err
	}
	if err := parsePPSTail(br, pps); err != nil {
		return nil, err
	}
	return pps, nil
}

func parsePPSSubpics(br *bitReader, pps *ppsInfo, sps *spsInfo) error {
	numSubpicsMinus1 := 0
	if pps.subpicMapping {
		if !pps.noPicPartition {
			v, err := br.ue()
			if err != nil {
				return fmt.Errorf("pps_num_subpics_minus1: %w", err)
			}
			numSubpicsMinus1 = int(v)
		}
		if _, err := br.ue(); err != nil {
			return fmt.Errorf("pps_subpic_id_len_minus1: %w", err)
		}
		pps.subpicIDs = make([]uint32, numSubpicsMinus1+1)
		for i := range pps.subpicIDs {
			v, err := br.bits(uint(sps.subpicIDLen))
			if err != nil {
				return fmt.Errorf("pps_subpic_id[%d]: %w", i, err)
			}
			pps.subpicIDs[i] = v
		}
	}
	pps.subPicIDVal = make([]uint32, sps.numSubpics)
	for i := range pps.subPicIDVal {
		switch {
		case sps.subpicMap && pps.subpicMapping && i < len(pps.subpicIDs):
			pps.subPicIDVal[i] = pps.subpicIDs[i]
		case sps.subpicMap && i < len(sps.subpicIDs):
			pps.subPicIDVal[i] = sps.subpicIDs[i]
		default:
			pps.subPicIDVal[i] = uint32(i)
		}
	}
	return nil
}

func parsePPSTilesAndSlices(br *bitReader, pps *ppsInfo, sps *spsInfo) error {
	if pps.noPicPartition {
		pps.numTileColumns, pps.numTileRows, pps.numTiles = 1, 1, 1
		pps.rectSlice = true
		pps.singleSlicePerSubpic = true
		pps.numSlicesInPic = 1
		pps.numSlicesInSubpic = []int{1}
		return nil
	}
	log2CTUMinus5, err := br.bits(2)
	if err != nil {
		return fmt.Errorf("pps_log2_ctu_size_minus5: %w", err)
	}
	ctbSize := uint32(1) << (log2CTUMinus5 + 5)
	picWidthCTBs := int((pps.width + ctbSize - 1) / ctbSize)
	picHeightCTBs := int((pps.height + ctbSize - 1) / ctbSize)
	co, err := br.ue()
	if err != nil {
		return fmt.Errorf("pps_num_exp_tile_columns_minus1: %w", err)
	}
	ro, err := br.ue()
	if err != nil {
		return fmt.Errorf("pps_num_exp_tile_rows_minus1: %w", err)
	}
	numExpCols, numExpRows := int(co)+1, int(ro)+1
	widths := make([]int, numExpCols)
	remainingW := picWidthCTBs
	for i := range widths {
		v, err := br.ue()
		if err != nil {
			return fmt.Errorf("pps_tile_column_width_minus1[%d]: %w", i, err)
		}
		widths[i] = int(v) + 1
		remainingW -= widths[i]
	}
	if len(widths) > 0 {
		unified := widths[len(widths)-1]
		for remainingW > 0 {
			n := unified
			if n > remainingW {
				n = remainingW
			}
			widths = append(widths, n)
			remainingW -= n
		}
	}
	heights := make([]int, numExpRows)
	remainingH := picHeightCTBs
	for i := range heights {
		v, err := br.ue()
		if err != nil {
			return fmt.Errorf("pps_tile_row_height_minus1[%d]: %w", i, err)
		}
		heights[i] = int(v) + 1
		remainingH -= heights[i]
	}
	if len(heights) > 0 {
		unified := heights[len(heights)-1]
		for remainingH > 0 {
			n := unified
			if n > remainingH {
				n = remainingH
			}
			heights = append(heights, n)
			remainingH -= n
		}
	}
	pps.numTileColumns, pps.numTileRows = len(widths), len(heights)
	pps.numTiles = pps.numTileColumns * pps.numTileRows
	if pps.numTiles > 1 {
		if _, err := br.flag(); err != nil {
			return fmt.Errorf("pps_loop_filter_across_tiles_enabled_flag: %w", err)
		}
		if pps.rectSlice, err = br.flag(); err != nil {
			return fmt.Errorf("pps_rect_slice_flag: %w", err)
		}
	} else {
		pps.rectSlice = true
	}
	if pps.rectSlice {
		if pps.singleSlicePerSubpic, err = br.flag(); err != nil {
			return fmt.Errorf("pps_single_slice_per_subpic_flag: %w", err)
		}
	} else {
		pps.singleSlicePerSubpic = true
	}
	if pps.rectSlice && !pps.singleSlicePerSubpic {
		n, err := br.ue()
		if err != nil {
			return fmt.Errorf("pps_num_slices_in_pic_minus1: %w", err)
		}
		numSlices := int(n) + 1
		tileIdxDelta := false
		if numSlices > 2 {
			if tileIdxDelta, err = br.flag(); err != nil {
				return fmt.Errorf("pps_tile_idx_delta_present_flag: %w", err)
			}
		}
		if err := skipPPSSliceLayout(br, numSlices, tileIdxDelta, widths, heights); err != nil {
			return err
		}
		pps.numSlicesInPic = numSlices
	} else if !pps.rectSlice {
		pps.numSlicesInPic = pps.numTiles
	} else if pps.singleSlicePerSubpic {
		pps.numSlicesInPic = sps.numSubpics
	} else {
		pps.numSlicesInPic = 1
	}
	if !pps.rectSlice || pps.singleSlicePerSubpic || pps.numSlicesInPic > 1 {
		if _, err := br.flag(); err != nil {
			return fmt.Errorf("pps_loop_filter_across_slices_enabled_flag: %w", err)
		}
	}
	pps.numSlicesInSubpic = make([]int, sps.numSubpics)
	if sps.numSubpics == 1 {
		pps.numSlicesInSubpic[0] = pps.numSlicesInPic
	} else if pps.singleSlicePerSubpic {
		for i := range pps.numSlicesInSubpic {
			pps.numSlicesInSubpic[i] = 1
		}
	} else {
		n := (pps.numSlicesInPic + sps.numSubpics - 1) / sps.numSubpics
		for i := range pps.numSlicesInSubpic {
			pps.numSlicesInSubpic[i] = n
		}
	}
	return nil
}

func skipPPSSliceLayout(br *bitReader, numSlices int, tileIdxDelta bool, widths, heights []int) error {
	tileIdx := 0
	prevSliceHeight := 1
	numCols, numRows := len(widths), len(heights)
	for i := 0; i < numSlices-1; i++ {
		tileX, tileY := tileIdx%numCols, tileIdx/numCols
		if tileY >= numRows {
			return fmt.Errorf("pps slice layout tile index %d is outside the picture", tileIdx)
		}
		sliceWidth := 1
		if tileX != numCols-1 {
			v, err := br.ue()
			if err != nil {
				return fmt.Errorf("pps_slice_width_in_tiles_minus1[%d]: %w", i, err)
			}
			sliceWidth = int(v) + 1
		}
		sliceHeight := prevSliceHeight
		if tileY == numRows-1 {
			sliceHeight = 1
		} else if tileIdxDelta || tileX == 0 {
			v, err := br.ue()
			if err != nil {
				return fmt.Errorf("pps_slice_height_in_tiles_minus1[%d]: %w", i, err)
			}
			sliceHeight = int(v) + 1
		}
		prevSliceHeight = sliceHeight
		if sliceWidth == 1 && sliceHeight == 1 && heights[tileY] > 1 {
			numExp, err := br.ue()
			if err != nil {
				return fmt.Errorf("pps_num_exp_slices_in_tile[%d]: %w", i, err)
			}
			slicesInTile := 1
			if numExp > 0 {
				remaining := heights[tileY]
				lastHeight := heights[tileY]
				for j := uint32(0); j < numExp; j++ {
					v, err := br.ue()
					if err != nil {
						return fmt.Errorf("pps_exp_slice_height_in_ctus_minus1[%d][%d]: %w", i, j, err)
					}
					lastHeight = int(v) + 1
					remaining -= lastHeight
				}
				uniform := lastHeight
				uniformCount := 0
				if uniform > 0 && remaining > 0 {
					uniformCount = (remaining + uniform - 1) / uniform
				}
				slicesInTile = int(numExp) + uniformCount
			}
			i += slicesInTile - 1
		}
		if i >= numSlices-1 {
			break
		}
		if tileIdxDelta {
			v, err := br.se()
			if err != nil {
				return fmt.Errorf("pps_tile_idx_delta_val[%d]: %w", i, err)
			}
			tileIdx += int(v)
		} else {
			tileIdx += sliceWidth
			if tileIdx%numCols == 0 {
				tileIdx += sliceHeight * numCols
			}
		}
	}
	return nil
}

func parsePPSTail(br *bitReader, pps *ppsInfo) error {
	var err error
	if _, err := br.flag(); err != nil {
		return fmt.Errorf("pps_cabac_init_present_flag: %w", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := br.ue(); err != nil {
			return fmt.Errorf("pps_num_ref_idx_default_active_minus1[%d]: %w", i, err)
		}
	}
	if pps.rpl1IdxPresent, err = br.flag(); err != nil {
		return fmt.Errorf("pps_rpl1_idx_present_flag: %w", err)
	}
	if pps.weightedPred, err = br.flag(); err != nil {
		return fmt.Errorf("pps_weighted_pred_flag: %w", err)
	}
	if pps.weightedBipred, err = br.flag(); err != nil {
		return fmt.Errorf("pps_weighted_bipred_flag: %w", err)
	}
	refWrap, err := br.flag()
	if err != nil {
		return fmt.Errorf("pps_ref_wraparound_enabled_flag: %w", err)
	}
	if refWrap {
		if _, err := br.ue(); err != nil {
			return fmt.Errorf("pps_pic_width_minus_wraparound_offset: %w", err)
		}
	}
	if _, err := br.se(); err != nil {
		return fmt.Errorf("pps_init_qp_minus26: %w", err)
	}
	if pps.cuQPDelta, err = br.flag(); err != nil {
		return fmt.Errorf("pps_cu_qp_delta_enabled_flag: %w", err)
	}
	if pps.chromaToolOffsets, err = br.flag(); err != nil {
		return fmt.Errorf("pps_chroma_tool_offsets_present_flag: %w", err)
	}
	if pps.chromaToolOffsets {
		if _, err := br.se(); err != nil {
			return fmt.Errorf("pps_cb_qp_offset: %w", err)
		}
		if _, err := br.se(); err != nil {
			return fmt.Errorf("pps_cr_qp_offset: %w", err)
		}
		jointPresent, err := br.flag()
		if err != nil {
			return fmt.Errorf("pps_joint_cbcr_qp_offset_present_flag: %w", err)
		}
		if jointPresent {
			if _, err := br.se(); err != nil {
				return fmt.Errorf("pps_joint_cbcr_qp_offset_value: %w", err)
			}
		}
		if _, err := br.flag(); err != nil {
			return fmt.Errorf("pps_slice_chroma_qp_offsets_present_flag: %w", err)
		}
		if pps.cuChromaQPList, err = br.flag(); err != nil {
			return fmt.Errorf("pps_cu_chroma_qp_offset_list_enabled_flag: %w", err)
		}
		if pps.cuChromaQPList {
			n, err := br.ue()
			if err != nil {
				return fmt.Errorf("pps_chroma_qp_offset_list_len_minus1: %w", err)
			}
			for i := uint32(0); i <= n; i++ {
				count := 2
				if jointPresent {
					count = 3
				}
				for j := 0; j < count; j++ {
					if _, err := br.se(); err != nil {
						return fmt.Errorf("pps_chroma_qp_offset_list[%d][%d]: %w", i, j, err)
					}
				}
			}
		}
	}
	if pps.dbfControl, err = br.flag(); err != nil {
		return fmt.Errorf("pps_deblocking_filter_control_present_flag: %w", err)
	}
	if pps.dbfControl {
		if pps.dbfOverride, err = br.flag(); err != nil {
			return fmt.Errorf("pps_deblocking_filter_override_enabled_flag: %w", err)
		}
		if pps.dbfDisabled, err = br.flag(); err != nil {
			return fmt.Errorf("pps_deblocking_filter_disabled_flag: %w", err)
		}
		if !pps.noPicPartition && pps.dbfOverride {
			if pps.dbfInfoInPH, err = br.flag(); err != nil {
				return fmt.Errorf("pps_dbf_info_in_ph_flag: %w", err)
			}
		}
		if !pps.dbfDisabled {
			for i := 0; i < 2; i++ {
				if _, err := br.se(); err != nil {
					return fmt.Errorf("pps_deblocking_offset: %w", err)
				}
			}
			if pps.chromaToolOffsets {
				for i := 0; i < 4; i++ {
					if _, err := br.se(); err != nil {
						return fmt.Errorf("pps_deblocking_chroma_offset: %w", err)
					}
				}
			}
		}
	}
	if !pps.noPicPartition {
		if pps.rplInfoInPH, err = br.flag(); err != nil {
			return fmt.Errorf("pps_rpl_info_in_ph_flag: %w", err)
		}
		if pps.saoInfoInPH, err = br.flag(); err != nil {
			return fmt.Errorf("pps_sao_info_in_ph_flag: %w", err)
		}
		if pps.alfInfoInPH, err = br.flag(); err != nil {
			return fmt.Errorf("pps_alf_info_in_ph_flag: %w", err)
		}
		if (pps.weightedPred || pps.weightedBipred) && pps.rplInfoInPH {
			if pps.wpInfoInPH, err = br.flag(); err != nil {
				return fmt.Errorf("pps_wp_info_in_ph_flag: %w", err)
			}
		}
		if pps.qpDeltaInfoInPH, err = br.flag(); err != nil {
			return fmt.Errorf("pps_qp_delta_info_in_ph_flag: %w", err)
		}
	}
	if pps.pictureHeaderExt, err = br.flag(); err != nil {
		return fmt.Errorf("pps_picture_header_extension_present_flag: %w", err)
	}
	if pps.sliceHeaderExt, err = br.flag(); err != nil {
		return fmt.Errorf("pps_slice_header_extension_present_flag: %w", err)
	}
	if _, err := br.flag(); err != nil {
		return fmt.Errorf("pps_extension_flag: %w", err)
	}
	return nil
}
