package vvc

import "fmt"

// parseSubpicInfo parses the sps_subpic_info_present_flag block (H.266 7.3.2.3).
func (s *SPS) parseSubpicInfo(r *BitReader) error {
	numSubpics, err := r.UE()
	if err != nil {
		return err
	}
	numSubpics++
	if numSubpics > 600 {
		return fmt.Errorf("sps: unreasonable sps_num_subpics_minus1+1 = %d", numSubpics)
	}
	flag := func() (bool, error) { v, e := r.U(1); return v == 1, e }
	s.IndependentSubpics, err = flag()
	if err != nil {
		return err
	}
	s.SubpicSameSize, err = flag()
	if err != nil {
		return err
	}
	picW := s.PicWidthInCtbs()
	picH := s.PicHeightInCtbs()
	xBits := CeilLog2(picW)
	yBits := CeilLog2(picH)
	type rawSubpic struct {
		x, y, w, h             uint32
		hasX, hasY, hasW, hasH bool
	}
	raw := make([]rawSubpic, numSubpics)
	treated := make([]bool, numSubpics)
	loopAcross := make([]bool, numSubpics)
	for i := uint32(0); i < numSubpics; i++ {
		if i > 0 && s.PicWidth > s.CtbSize() {
			v, e := r.U(xBits)
			if e != nil {
				return e
			}
			raw[i].x, raw[i].hasX = v, true
		}
		if i > 0 && s.PicHeight > s.CtbSize() {
			v, e := r.U(yBits)
			if e != nil {
				return e
			}
			raw[i].y, raw[i].hasY = v, true
		}
		if i < numSubpics-1 && s.PicWidth > s.CtbSize() {
			v, e := r.U(xBits)
			if e != nil {
				return e
			}
			raw[i].w, raw[i].hasW = v+1, true
		}
		if i < numSubpics-1 && s.PicHeight > s.CtbSize() {
			v, e := r.U(yBits)
			if e != nil {
				return e
			}
			raw[i].h, raw[i].hasH = v+1, true
		}
		if !s.IndependentSubpics {
			t, e := flag()
			if e != nil {
				return e
			}
			treated[i] = t
			l, e := flag()
			if e != nil {
				return e
			}
			loopAcross[i] = l
		} else {
			treated[i] = true
			loopAcross[i] = false
		}
	}
	idLenMinus1, err := r.UE()
	if err != nil {
		return err
	}
	s.SubpicIDLen = idLenMinus1 + 1
	explicit, err := flag()
	if err != nil {
		return err
	}
	ids := make([]uint32, numSubpics)
	for i := range ids {
		ids[i] = uint32(i)
	}
	if explicit {
		mappingPresent, e := flag()
		if e != nil {
			return e
		}
		if mappingPresent {
			s.SubpicIDMapping = true
			for i := uint32(0); i < numSubpics; i++ {
				v, e := r.U(int(s.SubpicIDLen))
				if e != nil {
					return e
				}
				ids[i] = v
			}
		}
	}
	// Derive the full layout.
	s.Subpics = make([]SubpicInfo, numSubpics)
	if s.SubpicSameSize {
		w0, h0 := raw[0].w, raw[0].h
		if w0 == 0 || h0 == 0 {
			return fmt.Errorf("sps: subpic_same_size but first subpic size not signalled")
		}
		numCols := picW / w0
		if numCols == 0 {
			return fmt.Errorf("sps: subpic width %d exceeds picture width %d CTBs", w0, picW)
		}
		for i := uint32(0); i < numSubpics; i++ {
			x := (i % numCols) * w0
			y := (i / numCols) * h0
			w, h := w0, h0
			if x+w > picW {
				w = picW - x
			}
			if y+h > picH {
				h = picH - y
			}
			raw[i].x, raw[i].y, raw[i].w, raw[i].h = x, y, w, h
		}
	} else {
		last := numSubpics - 1
		raw[last].w = picW - raw[last].x
		raw[last].h = picH - raw[last].y
	}
	for i := uint32(0); i < numSubpics; i++ {
		s.Subpics[i] = SubpicInfo{
			Index:            int(i),
			ID:               ids[i],
			CtuX:             raw[i].x,
			CtuY:             raw[i].y,
			CtuW:             raw[i].w,
			CtuH:             raw[i].h,
			TreatedAsPic:     treated[i],
			LoopFilterAcross: loopAcross[i],
		}
	}
	return nil
}

// parseProfileTierLevel parses profile_tier_level(1, maxNumSubLayersMinus1).
// general_constraints_info with gci_present_flag=1 is rejected (not needed
// for subpicture analysis and version-dependent in length).
func parseProfileTierLevel(r *BitReader, maxSubLayersMinus1 uint32) error {
	srcFlag, err := r.U(1)
	if err != nil {
		return err
	}
	if srcFlag == 0 {
		return fmt.Errorf("ptl: general_profile_source_flag=0 (v3 ols extension) not supported")
	}
	if _, err := r.U(8); err != nil { // general_tier_flag + general_profile_idc
		return err
	}
	if _, err := r.U(8); err != nil { // general_level_idc
		return err
	}
	if _, err := r.U(2); err != nil { // frame_only_constraint + multilayer_enabled
		return err
	}
	gciPresent, err := r.U(1)
	if err != nil {
		return err
	}
	if gciPresent == 1 {
		return fmt.Errorf("ptl: general_constraints_info not supported")
	}
	subLayerPresent := make([]bool, maxSubLayersMinus1)
	for i := uint32(0); i < maxSubLayersMinus1; i++ {
		v, e := r.U(1)
		if e != nil {
			return e
		}
		subLayerPresent[i] = v == 1
	}
	for r.Pos()%8 != 0 { // ptl_reserved_zero_bit
		if _, err := r.U(1); err != nil {
			return err
		}
	}
	for i := uint32(0); i < maxSubLayersMinus1; i++ {
		if subLayerPresent[i] {
			if _, err := r.U(8); err != nil { // sublayer_level_idc
				return err
			}
		}
	}
	numSubProfiles, err := r.U(8)
	if err != nil {
		return err
	}
	for i := uint32(0); i < numSubProfiles; i++ {
		if _, err := r.U(32); err != nil { // general_sub_profile_idc
			return err
		}
	}
	return nil
}

// parseDPBParameters parses dpb_parameters().
func parseDPBParameters(r *BitReader, maxSubLayersMinus1 uint32, subLayerInfoFlag bool) error {
	start := maxSubLayersMinus1
	if subLayerInfoFlag {
		start = 0
	}
	for i := start; i <= maxSubLayersMinus1; i++ {
		for f := 0; f < 3; f++ { // buffering, reorder, latency
			if _, err := r.UE(); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseRefPicListStruct parses ref_pic_list_struct() for short-term refs.
func parseRefPicListStruct(r *BitReader, s *SPS) (*RefPicList, error) {
	rpl := &RefPicList{}
	n, err := r.UE()
	if err != nil {
		return nil, err
	}
	rpl.NumRefEntries = n
	if n > 64 {
		return nil, fmt.Errorf("sps: unreasonable num_ref_entries %d", n)
	}
	ltrpInHeader := false
	if s.LongTermRefPics && n > 0 {
		v, e := r.U(1)
		if e != nil {
			return nil, e
		}
		ltrpInHeader = v == 1
	}
	for j := uint32(0); j < n; j++ {
		stRef := true
		if s.LongTermRefPics {
			v, e := r.U(1)
			if e != nil {
				return nil, e
			}
			stRef = v == 1
		}
		if stRef {
			absDelta, e := r.UE()
			if e != nil {
				return nil, e
			}
			delta := int32(absDelta)
			if absDelta > 0 {
				sign, e := r.U(1)
				if e != nil {
					return nil, e
				}
				if sign == 1 {
					delta = -int32(absDelta)
				}
			}
			rpl.DeltaPOCs = append(rpl.DeltaPOCs, delta)
		} else if !ltrpInHeader {
			if _, e := r.U(int(s.Log2MaxPOCLsb)); e != nil { // rpls_poc_lsb_lt
				return nil, e
			}
		}
	}
	return rpl, nil
}
