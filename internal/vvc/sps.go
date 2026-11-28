package vvc

import "fmt"

type refPicEntry struct {
	interLayer bool
	longTerm   bool
	absPOC     uint32
	pocLSB     uint32
}

type refPicList struct {
	numEntries   int
	ltrpInHeader bool
	entries      []refPicEntry
}

type spsInfo struct {
	id                            uint8
	vpsID                         uint8
	maxSublayers                  uint8
	chromaFormat                  uint8
	log2CTU                       uint8
	width                         uint32
	height                        uint32
	resChange                     bool
	subpicInfo                    bool
	numSubpics                    int
	subpicIDLen                   uint8
	subpicMap                     bool
	subpicMapPresent              bool
	subpicIDs                     []uint32
	bitDepthMinus8                uint8
	log2POC                       uint8
	pocMSBCycle                   bool
	pocMSBCycleLen                uint8
	extraPHBytes                  uint8
	extraPHBits                   []bool
	extraSHBytes                  uint8
	extraSHBits                   []bool
	log2MinCB                     uint8
	partitionOverride             bool
	dualTreeIntra                 bool
	log2DiffMinQTMinCBIntraLuma   uint32
	maxMTTDepthIntraLuma          uint32
	log2DiffMaxBTMinQTIntraLuma   uint32
	log2DiffMaxTTMinQTIntraLuma   uint32
	log2DiffMinQTMinCBIntraChroma uint32
	maxMTTDepthIntraChroma        uint32
	log2DiffMaxBTMinQTIntraChroma uint32
	log2DiffMaxTTMinQTIntraChroma uint32
	log2DiffMinQTMinCBInterLuma   uint32
	maxMTTDepthInterLuma          uint32
	log2DiffMaxBTMinQTInterLuma   uint32
	log2DiffMaxTTMinQTInterLuma   uint32
	transformSkip                 bool
	lfnst                         bool
	jointCBCR                     bool
	sao                           bool
	alf                           bool
	ccalf                         bool
	lmcs                          bool
	explicitScaling               bool
	weightedPred                  bool
	weightedBipred                bool
	longTermRefs                  bool
	interLayerPred                bool
	refWraparound                 bool
	temporalMVP                   bool
	sbtMVP                        bool
	amvr                          bool
	bdof                          bool
	bdofControlPH                 bool
	dmvr                          bool
	dmvrControlPH                 bool
	mmvdFullPelOnly               bool
	affineProf                    bool
	profControlPH                 bool
	numRefLists                   [2]int
	refLists                      [2][]refPicList
	virtualBoundariesEnabled      bool
	virtualBoundariesPresent      bool
}

func parseSPSIDBestEffort(rbsp []byte) uint8 {
	br := newBitReader(rbsp)
	id, _ := readU8(br, 4)
	return id
}

func parseSPS(rbsp []byte) (*spsInfo, error) {
	br := newBitReader(rbsp)
	sps := &spsInfo{}
	var err error

	if sps.id, err = readU8(br, 4); err != nil {
		return nil, fmt.Errorf("sps_seq_parameter_set_id: %w", err)
	}
	if sps.vpsID, err = readU8(br, 4); err != nil {
		return nil, fmt.Errorf("sps_video_parameter_set_id: %w", err)
	}
	if sps.maxSublayers, err = readU8(br, 3); err != nil {
		return nil, fmt.Errorf("sps_max_sublayers_minus1: %w", err)
	}
	if sps.chromaFormat, err = readU8(br, 2); err != nil {
		return nil, fmt.Errorf("sps_chroma_format_idc: %w", err)
	}
	log2CTUMinus5, err := readU8(br, 2)
	if err != nil {
		return nil, fmt.Errorf("sps_log2_ctu_size_minus5: %w", err)
	}
	sps.log2CTU = log2CTUMinus5 + 5

	ptlPresent, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_ptl_dpb_hrd_params_present_flag: %w", err)
	}
	if ptlPresent {
		if err := skipProfileTierLevel(br, int(sps.maxSublayers)); err != nil {
			return nil, fmt.Errorf("profile_tier_level: %w", err)
		}
	}
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("sps_gdr_enabled_flag: %w", err)
	}
	refResampling, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_ref_pic_resampling_enabled_flag: %w", err)
	}
	if refResampling {
		if sps.resChange, err = br.flag(); err != nil {
			return nil, fmt.Errorf("sps_res_change_in_clvs_allowed_flag: %w", err)
		}
	}
	if sps.width, err = br.ue(); err != nil {
		return nil, fmt.Errorf("sps_pic_width_max_in_luma_samples: %w", err)
	}
	if sps.height, err = br.ue(); err != nil {
		return nil, fmt.Errorf("sps_pic_height_max_in_luma_samples: %w", err)
	}
	confWin, err := br.flag()
	if err != nil {
		return nil, fmt.Errorf("sps_conformance_window_flag: %w", err)
	}
	if confWin {
		for i := 0; i < 4; i++ {
			if _, err := br.ue(); err != nil {
				return nil, fmt.Errorf("sps_conformance_window: %w", err)
			}
		}
	}
	if err := parseSPSSubpics(br, sps); err != nil {
		return nil, err
	}
	v, err := br.ue()
	if err != nil {
		return nil, fmt.Errorf("sps_bitdepth_minus8: %w", err)
	}
	sps.bitDepthMinus8 = uint8(v)
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("sps_entropy_coding_sync_enabled_flag: %w", err)
	}
	if _, err := br.flag(); err != nil {
		return nil, fmt.Errorf("sps_entry_point_offsets_present_flag: %w", err)
	}
	log2POCMinus4, err := readU8(br, 4)
	if err != nil {
		return nil, fmt.Errorf("sps_log2_max_pic_order_cnt_lsb_minus4: %w", err)
	}
	sps.log2POC = log2POCMinus4 + 4
	if sps.pocMSBCycle, err = br.flag(); err != nil {
		return nil, fmt.Errorf("sps_poc_msb_cycle_flag: %w", err)
	}
	if sps.pocMSBCycle {
		v, err := br.ue()
		if err != nil {
			return nil, fmt.Errorf("sps_poc_msb_cycle_len_minus1: %w", err)
		}
		sps.pocMSBCycleLen = uint8(v + 1)
	}
	if err := parseExtraBits(br, &sps.extraPHBytes, &sps.extraPHBits, "ph"); err != nil {
		return nil, err
	}
	if err := parseExtraBits(br, &sps.extraSHBytes, &sps.extraSHBits, "sh"); err != nil {
		return nil, err
	}
	if ptlPresent {
		sublayerDPB := false
		if sps.maxSublayers > 0 {
			sublayerDPB, err = br.flag()
			if err != nil {
				return nil, fmt.Errorf("sps_sublayer_dpb_params_flag: %w", err)
			}
		}
		if err := skipDPBParameters(br, int(sps.maxSublayers), sublayerDPB); err != nil {
			return nil, fmt.Errorf("dpb_parameters: %w", err)
		}
	}
	return parseSPSPartitionAndTools(br, sps)
}

func readU8(br *bitReader, n uint) (uint8, error) {
	v, err := br.bits(n)
	return uint8(v), err
}

func parseExtraBits(br *bitReader, count *uint8, bits *[]bool, name string) error {
	v, err := readU8(br, 2)
	if err != nil {
		return fmt.Errorf("sps_num_extra_%s_bytes: %w", name, err)
	}
	*count = v
	*bits = make([]bool, int(v)*8)
	for i := range *bits {
		if (*bits)[i], err = br.flag(); err != nil {
			return fmt.Errorf("sps_extra_%s_bit_present_flag[%d]: %w", name, i, err)
		}
	}
	return nil
}

func parseSPSSubpics(br *bitReader, sps *spsInfo) error {
	var err error
	if sps.subpicInfo, err = br.flag(); err != nil {
		return fmt.Errorf("sps_subpic_info_present_flag: %w", err)
	}
	if !sps.subpicInfo {
		sps.numSubpics = 1
		return nil
	}
	numMinus1, err := br.ue()
	if err != nil {
		return fmt.Errorf("sps_num_subpics_minus1: %w", err)
	}
	sps.numSubpics = int(numMinus1) + 1
	independent, sameSize := true, false
	if numMinus1 > 0 {
		if independent, err = br.flag(); err != nil {
			return fmt.Errorf("sps_independent_subpics_flag: %w", err)
		}
		if sameSize, err = br.flag(); err != nil {
			return fmt.Errorf("sps_subpic_same_size_flag: %w", err)
		}
	}
	if numMinus1 > 0 {
		ctb := uint32(1) << sps.log2CTU
		wCTUs := (sps.width + ctb - 1) / ctb
		hCTUs := (sps.height + ctb - 1) / ctb
		wLen, hLen := ceilLog2(int(wCTUs)), ceilLog2(int(hCTUs))
		if sps.width > ctb {
			if err := br.skip(int(wLen)); err != nil {
				return fmt.Errorf("sps_subpic_width_minus1[0]: %w", err)
			}
		}
		if sps.height > ctb {
			if err := br.skip(int(hLen)); err != nil {
				return fmt.Errorf("sps_subpic_height_minus1[0]: %w", err)
			}
		}
		if !independent {
			if _, err := br.bits(2); err != nil {
				return fmt.Errorf("sps_subpic_treated_as_pic_flag: %w", err)
			}
		}
		for i := 1; i <= int(numMinus1); i++ {
			if !sameSize {
				if sps.width > ctb {
					if err := br.skip(int(wLen)); err != nil {
						return fmt.Errorf("sps_subpic_ctu_top_left_x[%d]: %w", i, err)
					}
				}
				if sps.height > ctb {
					if err := br.skip(int(hLen)); err != nil {
						return fmt.Errorf("sps_subpic_ctu_top_left_y[%d]: %w", i, err)
					}
				}
				if i < int(numMinus1) && sps.width > ctb {
					if err := br.skip(int(wLen)); err != nil {
						return fmt.Errorf("sps_subpic_width_minus1[%d]: %w", i, err)
					}
				}
				if i < int(numMinus1) && sps.height > ctb {
					if err := br.skip(int(hLen)); err != nil {
						return fmt.Errorf("sps_subpic_height_minus1[%d]: %w", i, err)
					}
				}
			}
			if !independent {
				if _, err := br.bits(2); err != nil {
					return fmt.Errorf("sps_subpic_flags[%d]: %w", i, err)
				}
			}
		}
	}
	idLenMinus1, err := br.ue()
	if err != nil {
		return fmt.Errorf("sps_subpic_id_len_minus1: %w", err)
	}
	sps.subpicIDLen = uint8(idLenMinus1 + 1)
	if sps.subpicMap, err = br.flag(); err != nil {
		return fmt.Errorf("sps_subpic_id_mapping_explicitly_signalled_flag: %w", err)
	}
	if sps.subpicMap {
		if sps.subpicMapPresent, err = br.flag(); err != nil {
			return fmt.Errorf("sps_subpic_id_mapping_present_flag: %w", err)
		}
		if sps.subpicMapPresent {
			sps.subpicIDs = make([]uint32, sps.numSubpics)
			for i := range sps.subpicIDs {
				v, err := br.bits(uint(sps.subpicIDLen))
				if err != nil {
					return fmt.Errorf("sps_subpic_id[%d]: %w", i, err)
				}
				sps.subpicIDs[i] = v
			}
		}
	}
	return nil
}

func skipProfileTierLevel(br *bitReader, maxSublayers int) error {
	if err := br.skip(7); err != nil {
		return err
	}
	if _, err := br.flag(); err != nil {
		return err
	}
	if err := br.skip(8); err != nil {
		return err
	}
	if _, err := br.bits(2); err != nil {
		return err
	}
	if err := skipGeneralConstraintsInfo(br); err != nil {
		return err
	}
	present := make([]bool, maxSublayers)
	for i := 0; i < maxSublayers; i++ {
		var err error
		if present[i], err = br.flag(); err != nil {
			return err
		}
	}
	if err := br.align(); err != nil {
		return err
	}
	for i := 0; i < maxSublayers; i++ {
		if present[i] {
			if err := br.skip(8); err != nil {
				return err
			}
		}
	}
	n, err := br.bits(8)
	if err != nil {
		return err
	}
	return br.skip(int(n) * 32)
}

func skipGeneralConstraintsInfo(br *bitReader) error {
	present, err := br.flag()
	if err != nil {
		return err
	}
	if !present {
		return br.align()
	}
	if err := br.skip(3); err != nil {
		return err
	}
	if err := br.skip(6); err != nil {
		return err
	}
	if err := br.skip(10); err != nil {
		return err
	}
	if err := br.skip(6 + 2 + 3); err != nil {
		return err
	}
	if err := br.skip(6 + 16); err != nil {
		return err
	}
	if err := br.skip(13); err != nil {
		return err
	}
	if err := br.skip(6); err != nil {
		return err
	}
	n, err := br.bits(8)
	if err != nil {
		return err
	}
	used := 0
	if n > 5 {
		used = 6
		if err := br.skip(used); err != nil {
			return err
		}
	}
	if err := br.skip(int(n) - used); err != nil {
		return err
	}
	return br.align()
}

func skipDPBParameters(br *bitReader, maxSublayers int, sublayerInfo bool) error {
	start := maxSublayers
	if sublayerInfo {
		start = 0
	}
	for i := start; i <= maxSublayers; i++ {
		for j := 0; j < 3; j++ {
			if _, err := br.ue(); err != nil {
				return err
			}
		}
	}
	return nil
}
