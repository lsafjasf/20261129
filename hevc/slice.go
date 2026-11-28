package hevc

import (
	"fmt"
)

type SliceHeader struct {
	NALIndex     int
	FirstSegment bool
	NoOutput     bool
	PPSID        uint32
	Dependent    bool
	Address      uint32
	AddressBits  int

	SliceType              uint32
	POCLSB                 uint32
	SAOLuma                bool
	SAOChroma              bool
	DeblockingDisabled     bool
	LoopFilterAcrossSlices bool
	EntryPointOffsets      []uint32
	NumRefIdxL0            uint32
	NumRefIdxL1            uint32
	TemporalMVP            bool

	SuffixStartBit int
	PreAlignBit    int
	HeaderEndBit   int
}

func ParseSliceHeader(rbsp []byte, nalType uint8, pps *PPS, nalIndex int) (*SliceHeader, error) {
	if pps == nil || pps.SPS == nil {
		return nil, fmt.Errorf("slice has no active PPS/SPS")
	}
	sps := pps.SPS
	r := NewBitReader(rbsp)
	h := &SliceHeader{NALIndex: nalIndex, PPSID: pps.ID}
	var err error
	if h.FirstSegment, err = readBool(r); err != nil {
		return nil, err
	}
	if nalType >= NALBLAWLP && nalType <= 23 {
		if h.NoOutput, err = readBool(r); err != nil {
			return nil, err
		}
	}
	if h.PPSID, err = r.UE(); err != nil {
		return nil, err
	}
	if h.PPSID != pps.ID {
		return nil, fmt.Errorf("slice references PPS %d, active PPS is %d", h.PPSID, pps.ID)
	}
	if !h.FirstSegment {
		if pps.DependentSliceSegments {
			if h.Dependent, err = readBool(r); err != nil {
				return nil, err
			}
		}
		h.AddressBits = ceilLog2(sps.PicSizeInCtbsY)
		v, e := r.Bits(h.AddressBits)
		if e != nil {
			return nil, e
		}
		h.Address = uint32(v)
		if h.Address >= sps.PicSizeInCtbsY {
			return nil, fmt.Errorf("slice_segment_address %d exceeds %d", h.Address, sps.PicSizeInCtbsY-1)
		}
	}
	h.SuffixStartBit = r.Position()
	if !h.Dependent {
		if err = parseIndependentSliceFields(r, h, sps, pps, nalType); err != nil {
			return nil, err
		}
	}
	if pps.TilesEnabled || pps.EntropyCodingSync {
		n, e := r.UE()
		if e != nil {
			return nil, e
		}
		if n > 1024 {
			return nil, fmt.Errorf("unreasonable num_entry_point_offsets %d", n)
		}
		if n > 0 {
			offsetLen, e := r.UE()
			if e != nil {
				return nil, e
			}
			if offsetLen > 31 {
				return nil, fmt.Errorf("offset_len_minus1 %d exceeds 31", offsetLen)
			}
			h.EntryPointOffsets = make([]uint32, n)
			for i := range h.EntryPointOffsets {
				v, e := r.Bits(int(offsetLen + 1))
				if e != nil {
					return nil, e
				}
				h.EntryPointOffsets[i] = uint32(v)
			}
		}
	}
	if pps.SliceSegmentHeaderExtensionPresent {
		n, e := r.UE()
		if e != nil {
			return nil, e
		}
		if uint64(n)*8 > uint64(r.Remaining()) {
			return nil, fmt.Errorf("slice header extension length %d exceeds NAL", n)
		}
		if e = r.Skip(int(n) * 8); e != nil {
			return nil, e
		}
	}
	h.PreAlignBit = r.Position()
	if err = r.ReadByteAlignment(); err != nil {
		return nil, fmt.Errorf("byte alignment at bit %d: %w", h.PreAlignBit, err)
	}
	h.HeaderEndBit = r.Position()
	return h, nil
}

func parseIndependentSliceFields(r *BitReader, h *SliceHeader, sps *SPS, pps *PPS, nalType uint8) error {
	if err := r.Skip(int(pps.NumExtraSliceHeaderBits)); err != nil {
		return err
	}
	var err error
	if h.SliceType, err = r.UE(); err != nil {
		return err
	}
	if h.SliceType > 2 {
		return fmt.Errorf("invalid slice_type %d", h.SliceType)
	}
	if pps.OutputFlagPresent {
		if err = r.Skip(1); err != nil {
			return err
		}
	}
	if sps.SeparateColourPlane {
		if err = r.Skip(2); err != nil {
			return err
		}
	}
	numPicTotalCurr := uint32(0)
	if nalType != NALIDRWRADL && nalType != NALIDRNLP {
		v, err := r.Bits(int(sps.Log2MaxPOCLSB))
		if err != nil {
			return err
		}
		h.POCLSB = uint32(v)
		fromSPS, err := readBool(r)
		if err != nil {
			return err
		}
		if !fromSPS {
			rps, err := parseShortTermRPS(r, sps.NumShortTermRPS, sps.NumShortTermRPS,
				sps.ShortTermRPS, true)
			if err != nil {
				return err
			}
			numPicTotalCurr += rps.UsedCount
		} else {
			idx := uint32(0)
			if sps.NumShortTermRPS > 1 {
				bits := ceilLog2(sps.NumShortTermRPS)
				v, err := r.Bits(bits)
				if err != nil {
					return err
				}
				idx = uint32(v)
			}
			if idx >= sps.NumShortTermRPS {
				return fmt.Errorf("short_term_ref_pic_set_idx %d is out of range", idx)
			}
			numPicTotalCurr += sps.ShortTermRPS[idx].UsedCount
		}
		if sps.LongTermRefPicsPresent {
			numLongTermSPS, err := r.UE()
			if err != nil {
				return err
			}
			if numLongTermSPS > sps.NumLongTermRefPicsSPS {
				return fmt.Errorf("num_long_term_sps %d exceeds SPS count", numLongTermSPS)
			}
			numLongTermPics, err := r.UE()
			if err != nil {
				return err
			}
			if numLongTermSPS+numLongTermPics > 32 {
				return fmt.Errorf("too many long-term reference pictures")
			}
			numPicTotalCurr += sps.UsedLongTermRefPicsSPS
			for i := uint32(0); i < numLongTermSPS+numLongTermPics; i++ {
				if i < numLongTermSPS {
					if sps.NumLongTermRefPicsSPS > 1 {
						if err = r.Skip(ceilLog2(sps.NumLongTermRefPicsSPS)); err != nil {
							return err
						}
					}
				} else {
					if err = r.Skip(int(sps.Log2MaxPOCLSB)); err != nil {
						return err
					}
					used, err := readBool(r)
					if err != nil {
						return err
					}
					if used {
						numPicTotalCurr++
					}
				}
				present, err := readBool(r)
				if err != nil {
					return err
				}
				if present {
					if _, err = r.UE(); err != nil {
						return err
					}
				}
			}
		}
		if sps.TemporalMVPEnabled {
			if h.TemporalMVP, err = readBool(r); err != nil {
				return err
			}
		}
	}
	if sps.SAOEnabled {
		if h.SAOLuma, err = readBool(r); err != nil {
			return err
		}
		if sps.ChromaArrayType != 0 {
			if h.SAOChroma, err = readBool(r); err != nil {
				return err
			}
		}
	}
	h.DeblockingDisabled = pps.DeblockingFilterDisabled
	h.LoopFilterAcrossSlices = pps.LoopFilterAcrossSlices
	if h.SliceType == 0 || h.SliceType == 1 {
		if err = parseInterSliceFields(r, h, sps, pps, numPicTotalCurr); err != nil {
			return fmt.Errorf("inter slice fields at bit %d: %w", r.Position(), err)
		}
	}
	if _, err = r.SE(); err != nil {
		return fmt.Errorf("slice_qp_delta at bit %d: %w", r.Position(), err)
	}
	if pps.SliceChromaQPOffsetsPresent {
		if _, err = r.SE(); err != nil {
			return err
		}
		if _, err = r.SE(); err != nil {
			return err
		}
	}
	if pps.SliceActQPOffsetsPresent {
		for i := 0; i < 3; i++ {
			if _, err = r.SE(); err != nil {
				return err
			}
		}
	}
	if pps.ChromaQPOffsetListEnabled {
		if err = r.Skip(1); err != nil {
			return err
		}
	}
	if pps.DeblockingFilterOverrideEnabled {
		override, err := readBool(r)
		if err != nil {
			return err
		}
		if override {
			if h.DeblockingDisabled, err = readBool(r); err != nil {
				return err
			}
			if !h.DeblockingDisabled {
				if _, err = r.SE(); err != nil {
					return err
				}
				if _, err = r.SE(); err != nil {
					return err
				}
			}
		}
	}
	if pps.LoopFilterAcrossSlices &&
		(h.SAOLuma || h.SAOChroma || !h.DeblockingDisabled) {
		if h.LoopFilterAcrossSlices, err = readBool(r); err != nil {
			return err
		}
	}
	return nil
}

func parseInterSliceFields(r *BitReader, h *SliceHeader, sps *SPS, pps *PPS, numPicTotalCurr uint32) error {
	h.NumRefIdxL0 = pps.NumRefIdxL0DefaultActiveMinus1 + 1
	h.NumRefIdxL1 = pps.NumRefIdxL1DefaultActiveMinus1 + 1
	override, err := readBool(r)
	if err != nil {
		return err
	}
	if override {
		if h.NumRefIdxL0, err = r.UE(); err != nil {
			return err
		}
		h.NumRefIdxL0++
		if h.SliceType == 0 {
			if h.NumRefIdxL1, err = r.UE(); err != nil {
				return err
			}
			h.NumRefIdxL1++
		}
	}
	if h.NumRefIdxL0 == 0 || (h.SliceType == 0 && h.NumRefIdxL1 == 0) {
		return fmt.Errorf("zero active reference picture count")
	}
	if pps.ListsModificationPresent && numPicTotalCurr > 1 {
		if err = parseRefPicListModification(r, h.NumRefIdxL0, h.NumRefIdxL1, h.SliceType == 0); err != nil {
			return fmt.Errorf("reference list modification at bit %d: %w", r.Position(), err)
		}
	}
	if h.SliceType == 0 {
		if err = r.Skip(1); err != nil { // mvd_l1_zero_flag
			return err
		}
	}
	if pps.CABACInitPresent {
		if err = r.Skip(1); err != nil {
			return err
		}
	}
	if h.TemporalMVP {
		collocatedFromL0 := true
		if h.SliceType == 0 {
			collocatedFromL0, err = readBool(r)
			if err != nil {
				return err
			}
		}
		if (collocatedFromL0 && h.NumRefIdxL0 > 1) ||
			(!collocatedFromL0 && h.NumRefIdxL1 > 1) {
			if _, err = r.UE(); err != nil {
				return err
			}
		}
	}
	if (pps.WeightedPred && h.SliceType == 1) || (pps.WeightedBipred && h.SliceType == 0) {
		if err = parsePredWeightTable(r, h, sps); err != nil {
			return fmt.Errorf("prediction weight table at bit %d: %w", r.Position(), err)
		}
	}
	if _, err = r.UE(); err != nil { // five_minus_max_num_merge_cand
		return fmt.Errorf("five_minus_max_num_merge_cand at bit %d: %w", r.Position(), err)
	}
	if sps.MotionVectorResolution == 2 {
		if err = r.Skip(1); err != nil {
			return err
		}
	}
	return nil
}

func parseRefPicListModification(r *BitReader, numL0, numL1 uint32, hasL1 bool) error {
	flag, err := readBool(r)
	if err != nil {
		return err
	}
	if flag {
		bits := ceilLog2(numL0)
		for i := uint32(0); i < numL0; i++ {
			if err = r.Skip(bits); err != nil {
				return err
			}
		}
	}
	if hasL1 {
		flag, err = readBool(r)
		if err != nil {
			return err
		}
		if flag {
			bits := ceilLog2(numL1)
			for i := uint32(0); i < numL1; i++ {
				if err = r.Skip(bits); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func parsePredWeightTable(r *BitReader, h *SliceHeader, sps *SPS) error {
	if _, err := r.UE(); err != nil {
		return err
	}
	if sps.ChromaArrayType != 0 {
		if _, err := r.SE(); err != nil {
			return err
		}
	}
	if err := parseWeightList(r, h.NumRefIdxL0, sps.ChromaArrayType != 0); err != nil {
		return err
	}
	if h.SliceType == 0 {
		if err := parseWeightList(r, h.NumRefIdxL1, sps.ChromaArrayType != 0); err != nil {
			return err
		}
	}
	return nil
}

func parseWeightList(r *BitReader, n uint32, hasChroma bool) error {
	lumaFlags := make([]bool, n)
	chromaFlags := make([]bool, n)
	for i := uint32(0); i < n; i++ {
		var err error
		if lumaFlags[i], err = readBool(r); err != nil {
			return err
		}
		if hasChroma {
			if chromaFlags[i], err = readBool(r); err != nil {
				return err
			}
		}
	}
	for i := uint32(0); i < n; i++ {
		if lumaFlags[i] {
			if _, err := r.SE(); err != nil {
				return err
			}
			if _, err := r.SE(); err != nil {
				return err
			}
		}
		if chromaFlags[i] {
			for j := 0; j < 4; j++ {
				if _, err := r.SE(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func ceilLog2(v uint32) int {
	if v <= 1 {
		return 0
	}
	bits := 0
	for x := v - 1; x > 0; x >>= 1 {
		bits++
	}
	return bits
}
