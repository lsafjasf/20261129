package vvc

import "fmt"

type pictureHeaderInfo struct {
	gdrOrIRAP      bool
	nonRef         bool
	gdr            bool
	interAllowed   bool
	intraAllowed   bool
	ppsID          uint8
	alfEnabled     bool
	lmcsEnabled    bool
	scalingEnabled bool
	refLists       [2]refPicList
	aps            []APSUse
}

func parsePictureHeaderPrefix(br *bitReader) (*pictureHeaderInfo, error) {
	ph := &pictureHeaderInfo{}
	var err error
	if ph.gdrOrIRAP, err = br.flag(); err != nil {
		return nil, fmt.Errorf("ph_gdr_or_irap_pic_flag: %w", err)
	}
	if ph.nonRef, err = br.flag(); err != nil {
		return nil, fmt.Errorf("ph_non_ref_pic_flag: %w", err)
	}
	if ph.gdrOrIRAP {
		if ph.gdr, err = br.flag(); err != nil {
			return nil, fmt.Errorf("ph_gdr_pic_flag: %w", err)
		}
	}
	if ph.interAllowed, err = br.flag(); err != nil {
		return nil, fmt.Errorf("ph_inter_slice_allowed_flag: %w", err)
	}
	if ph.interAllowed {
		if ph.intraAllowed, err = br.flag(); err != nil {
			return nil, fmt.Errorf("ph_intra_slice_allowed_flag: %w", err)
		}
	} else {
		ph.intraAllowed = true
	}
	v, err := br.ue()
	if err != nil {
		return nil, fmt.Errorf("ph_pic_parameter_set_id: %w", err)
	}
	if v > 63 {
		return nil, fmt.Errorf("ph_pic_parameter_set_id %d is out of range", v)
	}
	ph.ppsID = uint8(v)
	return ph, nil
}

func parsePictureHeaderRemainder(br *bitReader, ph *pictureHeaderInfo, sps *spsInfo, pps *ppsInfo, via string) error {
	if _, err := br.bits(uint(sps.log2POC)); err != nil {
		return fmt.Errorf("ph_pic_order_cnt_lsb: %w", err)
	}
	if ph.gdr {
		if _, err := br.ue(); err != nil {
			return fmt.Errorf("ph_recovery_poc_cnt: %w", err)
		}
	}
	for i := 0; i < int(sps.extraPHBytes)*8; i++ {
		if sps.extraPHBits[i] {
			if _, err := br.flag(); err != nil {
				return fmt.Errorf("ph_extra_bit[%d]: %w", i, err)
			}
		}
	}
	if sps.pocMSBCycle {
		present, err := br.flag()
		if err != nil {
			return fmt.Errorf("ph_poc_msb_cycle_present_flag: %w", err)
		}
		if present {
			if _, err := br.bits(uint(sps.pocMSBCycleLen)); err != nil {
				return fmt.Errorf("ph_poc_msb_cycle_val: %w", err)
			}
		}
	}
	if err := parsePHAdaptationRefs(br, ph, sps, pps, via); err != nil {
		return err
	}
	return parsePHAfterAdaptationRefs(br, ph, sps, pps)
}

func parsePHAdaptationRefs(br *bitReader, ph *pictureHeaderInfo, sps *spsInfo, pps *ppsInfo, via string) error {
	var err error
	if sps.alf && pps.alfInfoInPH {
		if ph.alfEnabled, err = br.flag(); err != nil {
			return fmt.Errorf("ph_alf_enabled_flag: %w", err)
		}
		if ph.alfEnabled {
			n, err := br.bits(3)
			if err != nil {
				return fmt.Errorf("ph_num_alf_aps_ids_luma: %w", err)
			}
			for i := uint32(0); i < n; i++ {
				id, err := br.bits(3)
				if err != nil {
					return fmt.Errorf("ph_alf_aps_id_luma[%d]: %w", i, err)
				}
				ph.aps = append(ph.aps, APSUse{Type: APSALF, ID: uint8(id), Via: via})
			}
			cb, cr := false, false
			if sps.chromaFormat != 0 {
				if cb, err = br.flag(); err != nil {
					return fmt.Errorf("ph_alf_cb_enabled_flag: %w", err)
				}
				if cr, err = br.flag(); err != nil {
					return fmt.Errorf("ph_alf_cr_enabled_flag: %w", err)
				}
			}
			if cb || cr {
				id, err := br.bits(3)
				if err != nil {
					return fmt.Errorf("ph_alf_aps_id_chroma: %w", err)
				}
				ph.aps = append(ph.aps, APSUse{Type: APSALF, ID: uint8(id), Via: via})
			}
			if sps.ccalf {
				ccb, err := br.flag()
				if err != nil {
					return fmt.Errorf("ph_alf_cc_cb_enabled_flag: %w", err)
				}
				if ccb {
					id, err := br.bits(3)
					if err != nil {
						return fmt.Errorf("ph_alf_cc_cb_aps_id: %w", err)
					}
					ph.aps = append(ph.aps, APSUse{Type: APSALF, ID: uint8(id), Via: via})
				}
				ccr, err := br.flag()
				if err != nil {
					return fmt.Errorf("ph_alf_cc_cr_enabled_flag: %w", err)
				}
				if ccr {
					id, err := br.bits(3)
					if err != nil {
						return fmt.Errorf("ph_alf_cc_cr_aps_id: %w", err)
					}
					ph.aps = append(ph.aps, APSUse{Type: APSALF, ID: uint8(id), Via: via})
				}
			}
		}
	}
	if sps.lmcs {
		if ph.lmcsEnabled, err = br.flag(); err != nil {
			return fmt.Errorf("ph_lmcs_enabled_flag: %w", err)
		}
		if ph.lmcsEnabled {
			id, err := br.bits(2)
			if err != nil {
				return fmt.Errorf("ph_lmcs_aps_id: %w", err)
			}
			ph.aps = append(ph.aps, APSUse{Type: APSLMCS, ID: uint8(id), Via: via})
			if sps.chromaFormat != 0 {
				if _, err := br.flag(); err != nil {
					return fmt.Errorf("ph_chroma_residual_scale_flag: %w", err)
				}
			}
		}
	}
	if sps.explicitScaling {
		if ph.scalingEnabled, err = br.flag(); err != nil {
			return fmt.Errorf("ph_explicit_scaling_list_enabled_flag: %w", err)
		}
		if ph.scalingEnabled {
			id, err := br.bits(3)
			if err != nil {
				return fmt.Errorf("ph_scaling_list_aps_id: %w", err)
			}
			ph.aps = append(ph.aps, APSUse{Type: APSScaling, ID: uint8(id), Via: via})
		}
	}
	return nil
}
