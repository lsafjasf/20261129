package vvc

import "fmt"

// SubpicInfo describes one subpicture derived from SPS (and PPS id mapping).
type SubpicInfo struct {
	Index            int
	ID               uint32 // effective subpic id (SPS or PPS mapping)
	CtuX             uint32 // sps_subpic_ctu_top_left_x
	CtuY             uint32 // sps_subpic_ctu_top_left_y
	CtuW             uint32 // width in CTUs
	CtuH             uint32 // height in CTUs
	TreatedAsPic     bool   // sps_subpic_treated_as_pic_flag (1 if independent_subpics)
	LoopFilterAcross bool   // sps_loop_filter_across_subpic_enabled_flag
}

// RefPicList is one ref_pic_list_struct.
type RefPicList struct {
	NumRefEntries uint32
	DeltaPOCs     []int32 // signed POC deltas of short-term refs (negative = earlier)
}

// SPS holds the seq_parameter_set fields needed for subpicture/reference analysis.
type SPS struct {
	ID                  uint32
	VPSID               uint32
	MaxSublayersMinus1  uint32
	ChromaFormatIDC     uint32
	Log2CtuSizeMinus5   uint32
	PTLPresent          bool
	GDREnabled          bool
	RefPicResampling    bool
	ResChangeInCLVS     bool
	PicWidth            uint32 // sps_pic_width_max_in_luma_samples
	PicHeight           uint32
	ConfWindow          bool
	BitDepthMinus8      uint32
	EntropyCodingSync   bool   // WPP
	EntryPointOffsets   bool   // sps_entry_point_offsets_present_flag
	Log2MaxPOCLsb       uint32 // sps_log2_max_pic_order_cnt_lsb_minus4 + 4
	POCMsbCycleFlag     bool
	POCMsbCycleLen      uint32
	LongTermRefPics     bool
	IDRRefPicList       bool // sps_idr_rpl_present_flag
	RPL1SameAsRPL0      bool
	NumExtraSHBitsBytes uint32
	NumExtraPHBitsBytes uint32

	SubpicInfoPresent  bool
	IndependentSubpics bool
	SubpicSameSize     bool
	Subpics            []SubpicInfo
	SubpicIDLen        uint32 // sps_subpic_id_len_minus1 + 1
	SubpicIDMapping    bool   // mapping signalled in SPS

	NumRefPicLists [2]uint32
	RefPicLists    [2][]RefPicList
}

// CtbLog2Size returns log2 of the CTB size.
func (s *SPS) CtbLog2Size() uint32 { return s.Log2CtuSizeMinus5 + 5 }

// CtbSize returns the CTB size in luma samples.
func (s *SPS) CtbSize() uint32 { return 1 << s.CtbLog2Size() }

// PicWidthInCtbs returns ceil(width / CtbSize).
func (s *SPS) PicWidthInCtbs() uint32 {
	return (s.PicWidth + s.CtbSize() - 1) / s.CtbSize()
}

// PicHeightInCtbs returns ceil(height / CtbSize).
func (s *SPS) PicHeightInCtbs() uint32 {
	return (s.PicHeight + s.CtbSize() - 1) / s.CtbSize()
}

// SubpicByID returns the subpicture with the given id, or nil.
func (s *SPS) SubpicByID(id uint32) *SubpicInfo {
	for i := range s.Subpics {
		if s.Subpics[i].ID == id {
			return &s.Subpics[i]
		}
	}
	return nil
}

// ParseSPS parses the SPS RBSP through the reference-picture-list section,
// which covers everything needed for subpicture and reference analysis.
func ParseSPS(rbsp []byte) (*SPS, error) {
	r := NewBitReader(rbsp)
	s := &SPS{}
	var err error
	u4 := func() uint32 { v, e := r.U(4); err = firstErr(err, e); return v }
	u1 := func() bool { v, e := r.U(1); err = firstErr(err, e); return v == 1 }
	ue := func() uint32 { v, e := r.UE(); err = firstErr(err, e); return v }

	s.ID = u4()
	s.VPSID = u4()
	v, e := r.U(3)
	err = firstErr(err, e)
	s.MaxSublayersMinus1 = v
	v, e = r.U(2)
	err = firstErr(err, e)
	s.ChromaFormatIDC = v
	v, e = r.U(2)
	err = firstErr(err, e)
	s.Log2CtuSizeMinus5 = v
	ptlPresent := u1() // sps_ptl_dpb_hrd_params_present_flag
	s.PTLPresent = ptlPresent
	if ptlPresent {
		if e := parseProfileTierLevel(r, s.MaxSublayersMinus1); e != nil {
			return nil, fmt.Errorf("sps: %w", e)
		}
	}
	s.GDREnabled = u1()
	s.RefPicResampling = u1()
	if s.RefPicResampling {
		s.ResChangeInCLVS = u1()
	}
	s.PicWidth = ue()
	s.PicHeight = ue()
	s.ConfWindow = u1()
	if s.ConfWindow {
		ue()
		ue()
		ue()
		ue()
	}
	if err != nil {
		return nil, fmt.Errorf("sps: %w", err)
	}
	s.SubpicInfoPresent = u1()
	if s.SubpicInfoPresent {
		if e := s.parseSubpicInfo(r); e != nil {
			return nil, fmt.Errorf("sps: %w", e)
		}
	}
	s.BitDepthMinus8 = ue()
	s.EntropyCodingSync = u1()
	s.EntryPointOffsets = u1()
	v, e = r.U(4)
	err = firstErr(err, e)
	s.Log2MaxPOCLsb = v + 4
	s.POCMsbCycleFlag = u1()
	if s.POCMsbCycleFlag {
		s.POCMsbCycleLen = ue() + 1
	}
	v, e = r.U(2)
	err = firstErr(err, e)
	s.NumExtraSHBitsBytes = v
	v, e = r.U(2)
	err = firstErr(err, e)
	s.NumExtraPHBitsBytes = v
	for i := uint32(0); i < 8*s.NumExtraSHBitsBytes; i++ {
		u1() // sps_extra_sh_bit_present_flag
	}
	for i := uint32(0); i < 8*s.NumExtraPHBitsBytes; i++ {
		u1() // sps_extra_ph_bit_present_flag
	}
	sublayerDPB := u1() // sps_sublayer_dpb_params_flag
	if ptlPresent {
		if e := parseDPBParameters(r, s.MaxSublayersMinus1, sublayerDPB); e != nil {
			return nil, fmt.Errorf("sps: %w", e)
		}
	}
	s.LongTermRefPics = u1()
	interLayerPred := u1()
	if interLayerPred {
		return nil, fmt.Errorf("sps: inter-layer prediction not supported")
	}
	s.IDRRefPicList = u1()
	s.RPL1SameAsRPL0 = u1()
	numLists := 2
	if s.RPL1SameAsRPL0 {
		numLists = 1
	}
	for i := 0; i < numLists; i++ {
		s.NumRefPicLists[i] = ue()
		for j := uint32(0); j < s.NumRefPicLists[i]; j++ {
			rpl, e := parseRefPicListStruct(r, s)
			err = firstErr(err, e)
			s.RefPicLists[i] = append(s.RefPicLists[i], *rpl)
		}
	}
	if s.RPL1SameAsRPL0 {
		s.NumRefPicLists[1] = s.NumRefPicLists[0]
		s.RefPicLists[1] = s.RefPicLists[0]
	}
	if err != nil {
		return nil, fmt.Errorf("sps: %w", err)
	}
	return s, nil
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
