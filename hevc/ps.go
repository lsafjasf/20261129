package hevc

import (
	"errors"
	"fmt"
)

type ShortTermRPS struct {
	NumNegativePics uint32
	NumPositivePics uint32
	NumDeltaPocs    uint32
	UsedNegative    []bool
	UsedPositive    []bool
	UsedCount       uint32
}

type SPS struct {
	VPSID                  uint8
	MaxSubLayersMinus1     uint8
	TemporalIDNesting      bool
	GeneralTierFlag        bool
	GeneralLevelIDC        uint8
	ID                     uint32
	ChromaFormatIDC        uint32
	SeparateColourPlane    bool
	Width                  uint32
	Height                 uint32
	ConformanceWindow      bool
	ConfWinLeft            uint32
	ConfWinRight           uint32
	ConfWinTop             uint32
	ConfWinBottom          uint32
	BitDepthLuma           uint8
	BitDepthChroma         uint8
	Log2MaxPOCLSB          uint8
	Log2MinCodingBlockSize uint8
	CtbLog2SizeY           uint8
	Log2MinTransformBlock  uint8
	Log2MaxTransformBlock  uint8
	ScalingListEnabled     bool
	AmpEnabled             bool
	SAOEnabled             bool
	PCMEnabled             bool
	NumShortTermRPS        uint32
	ShortTermRPS           []ShortTermRPS
	LongTermRefPicsPresent bool
	NumLongTermRefPicsSPS  uint32
	UsedLongTermRefPicsSPS uint32
	TemporalMVPEnabled     bool
	StrongIntraSmoothing   bool
	VUIParametersPresent   bool
	RangeExtension         bool
	SCCExtension           bool
	MotionVectorResolution uint8
	IntraBoundaryFilterOff bool
	PicWidthInCtbsY        uint32
	PicHeightInCtbsY       uint32
	PicSizeInCtbsY         uint32
	SubWidthC              uint32
	SubHeightC             uint32
	ChromaArrayType        uint32
	BitsConsumed           int
}

func (s *SPS) CTBLog2SizeY() uint8 { return s.CtbLog2SizeY }

func (s *SPS) CroppedWidth() uint32 {
	w := s.Width
	if s.ConformanceWindow {
		crop := s.SubWidthC * (s.ConfWinLeft + s.ConfWinRight)
		if crop < w {
			w -= crop
		}
	}
	return w
}

func (s *SPS) CroppedHeight() uint32 {
	h := s.Height
	if s.ConformanceWindow {
		crop := s.SubHeightC * (s.ConfWinTop + s.ConfWinBottom)
		if crop < h {
			h -= crop
		}
	}
	return h
}

type PPS struct {
	ID                                 uint32
	SPSID                              uint32
	DependentSliceSegments             bool
	OutputFlagPresent                  bool
	NumExtraSliceHeaderBits            uint8
	SignDataHiding                     bool
	CABACInitPresent                   bool
	NumRefIdxL0DefaultActiveMinus1     uint32
	NumRefIdxL1DefaultActiveMinus1     uint32
	ConstrainedIntraPred               bool
	TransformSkipEnabled               bool
	CUQPDeltaEnabled                   bool
	SliceChromaQPOffsetsPresent        bool
	WeightedPred                       bool
	WeightedBipred                     bool
	TilesEnabled                       bool
	EntropyCodingSync                  bool
	NumTileColumnsMinus1               uint32
	NumTileRowsMinus1                  uint32
	UniformSpacing                     bool
	ColumnWidthMinus1                  []uint32
	RowHeightMinus1                    []uint32
	ColumnWidth                        []uint32
	RowHeight                          []uint32
	LoopFilterAcrossTiles              bool
	LoopFilterAcrossSlices             bool
	DeblockingFilterControlPresent     bool
	DeblockingFilterOverrideEnabled    bool
	DeblockingFilterDisabled           bool
	PPSBetaOffsetDiv2                  int32
	PPSTCOffsetDiv2                    int32
	ListsModificationPresent           bool
	Log2ParallelMergeLevelMinus2       uint32
	SliceSegmentHeaderExtensionPresent bool
	RangeExtensionPresent              bool
	MultilayerExtensionPresent         bool
	ThreeDExtensionPresent             bool
	SCCExtensionPresent                bool
	ChromaQPOffsetListEnabled          bool
	SliceActQPOffsetsPresent           bool
	SPS                                *SPS
	BitsConsumed                       int
}

func (p *PPS) TileColumnCount() uint32 {
	if !p.TilesEnabled {
		return 1
	}
	return p.NumTileColumnsMinus1 + 1
}

func (p *PPS) TileRowCount() uint32 {
	if !p.TilesEnabled {
		return 1
	}
	return p.NumTileRowsMinus1 + 1
}

func ParseSPS(rbsp []byte) (*SPS, error) {
	r := NewBitReader(rbsp)
	s := &SPS{}
	var err error
	if s.VPSID, err = readU8(r, 4); err != nil {
		return nil, err
	}
	if s.MaxSubLayersMinus1, err = readU8(r, 3); err != nil {
		return nil, err
	}
	if s.TemporalIDNesting, err = readBool(r); err != nil {
		return nil, err
	}
	if err = parseProfileTierLevel(r, true, s.MaxSubLayersMinus1, s); err != nil {
		return nil, err
	}
	if s.ID, err = r.UE(); err != nil {
		return nil, err
	}
	if s.ChromaFormatIDC, err = r.UE(); err != nil {
		return nil, err
	}
	if s.ChromaFormatIDC > 3 {
		return nil, fmt.Errorf("SPS %d: chroma_format_idc %d is invalid", s.ID, s.ChromaFormatIDC)
	}
	if s.ChromaFormatIDC == 3 {
		if s.SeparateColourPlane, err = readBool(r); err != nil {
			return nil, err
		}
	}
	if s.Width, err = r.UE(); err != nil {
		return nil, err
	}
	if s.Height, err = r.UE(); err != nil {
		return nil, err
	}
	if s.Width == 0 || s.Height == 0 {
		return nil, fmt.Errorf("SPS %d: zero picture dimensions", s.ID)
	}
	if s.ConformanceWindow, err = readBool(r); err != nil {
		return nil, err
	}
	if s.ConformanceWindow {
		if s.ConfWinLeft, err = r.UE(); err != nil {
			return nil, err
		}
		if s.ConfWinRight, err = r.UE(); err != nil {
			return nil, err
		}
		if s.ConfWinTop, err = r.UE(); err != nil {
			return nil, err
		}
		if s.ConfWinBottom, err = r.UE(); err != nil {
			return nil, err
		}
	}
	var depth uint32
	if depth, err = r.UE(); err != nil {
		return nil, err
	}
	s.BitDepthLuma = uint8(depth + 8)
	if depth, err = r.UE(); err != nil {
		return nil, err
	}
	s.BitDepthChroma = uint8(depth + 8)
	if s.SubWidthC, s.SubHeightC, err = chromaSubsampling(s.ChromaFormatIDC); err != nil {
		return nil, err
	}
	if s.ChromaFormatIDC == 0 || s.SeparateColourPlane {
		s.ChromaArrayType = 0
	} else {
		s.ChromaArrayType = s.ChromaFormatIDC
	}
	var v uint32
	if v, err = r.UE(); err != nil {
		return nil, err
	}
	s.Log2MaxPOCLSB = uint8(v + 4)
	orderingPresent, err := readBool(r)
	if err != nil {
		return nil, err
	}
	startLayer := uint8(0)
	if !orderingPresent {
		startLayer = s.MaxSubLayersMinus1
	}
	for i := startLayer; i <= s.MaxSubLayersMinus1; i++ {
		if _, err = r.UE(); err != nil {
			return nil, err
		}
		if _, err = r.UE(); err != nil {
			return nil, err
		}
		if _, err = r.UE(); err != nil {
			return nil, err
		}
	}
	if s.Log2MinCodingBlockSize, err = readU8UE(r); err != nil {
		return nil, err
	}
	s.Log2MinCodingBlockSize += 3
	if s.CtbLog2SizeY, err = readU8UE(r); err != nil {
		return nil, err
	}
	s.CtbLog2SizeY += s.Log2MinCodingBlockSize
	if s.CtbLog2SizeY < 4 || s.CtbLog2SizeY > 6 {
		return nil, fmt.Errorf("SPS %d: CtbLog2SizeY %d is outside 4..6", s.ID, s.CtbLog2SizeY)
	}
	if s.Log2MinTransformBlock, err = readU8UE(r); err != nil {
		return nil, err
	}
	s.Log2MinTransformBlock += 2
	if s.Log2MaxTransformBlock, err = readU8UE(r); err != nil {
		return nil, err
	}
	s.Log2MaxTransformBlock += s.Log2MinTransformBlock
	if _, err = r.UE(); err != nil {
		return nil, err
	}
	if _, err = r.UE(); err != nil {
		return nil, err
	}
	if s.ScalingListEnabled, err = readBool(r); err != nil {
		return nil, err
	}
	if s.ScalingListEnabled {
		present, e := readBool(r)
		if e != nil {
			return nil, e
		}
		if present {
			if e = skipScalingList(r); e != nil {
				return nil, e
			}
		}
	}
	if s.AmpEnabled, err = readBool(r); err != nil {
		return nil, err
	}
	if s.SAOEnabled, err = readBool(r); err != nil {
		return nil, err
	}
	if s.PCMEnabled, err = readBool(r); err != nil {
		return nil, err
	}
	if s.PCMEnabled {
		if err = r.Skip(4 + 4); err != nil {
			return nil, err
		}
		if _, err = r.UE(); err != nil {
			return nil, err
		}
		if _, err = r.UE(); err != nil {
			return nil, err
		}
		if err = r.Skip(1); err != nil {
			return nil, err
		}
	}
	if s.NumShortTermRPS, err = r.UE(); err != nil {
		return nil, err
	}
	if s.NumShortTermRPS > 64 {
		return nil, fmt.Errorf("SPS %d: unreasonable num_short_term_ref_pic_sets %d", s.ID, s.NumShortTermRPS)
	}
	s.ShortTermRPS = make([]ShortTermRPS, s.NumShortTermRPS)
	for i := uint32(0); i < s.NumShortTermRPS; i++ {
		rps, e := parseShortTermRPS(r, i, s.NumShortTermRPS, s.ShortTermRPS, false)
		if e != nil {
			return nil, e
		}
		s.ShortTermRPS[i] = rps
	}
	if s.LongTermRefPicsPresent, err = readBool(r); err != nil {
		return nil, err
	}
	if s.LongTermRefPicsPresent {
		if s.NumLongTermRefPicsSPS, err = r.UE(); err != nil {
			return nil, err
		}
		if s.NumLongTermRefPicsSPS > 32 {
			return nil, fmt.Errorf("SPS %d: unreasonable num_long_term_ref_pics_sps", s.ID)
		}
		for i := uint32(0); i < s.NumLongTermRefPicsSPS; i++ {
			if err = r.Skip(int(s.Log2MaxPOCLSB)); err != nil {
				return nil, err
			}
			used, e := readBool(r)
			if e != nil {
				return nil, e
			}
			if used {
				s.UsedLongTermRefPicsSPS++
			}
		}
	}
	if s.TemporalMVPEnabled, err = readBool(r); err != nil {
		return nil, err
	}
	if s.StrongIntraSmoothing, err = readBool(r); err != nil {
		return nil, err
	}
	if s.VUIParametersPresent, err = readBool(r); err != nil {
		return nil, err
	}
	s.BitsConsumed = r.Position()
	s.PicWidthInCtbsY = divCeil(s.Width, 1<<s.CtbLog2SizeY)
	s.PicHeightInCtbsY = divCeil(s.Height, 1<<s.CtbLog2SizeY)
	s.PicSizeInCtbsY = s.PicWidthInCtbsY * s.PicHeightInCtbsY
	_ = s.CroppedWidth()
	_ = s.CroppedHeight()
	return s, nil
}

func ParsePPS(rbsp []byte, sps *SPS) (*PPS, error) {
	r := NewBitReader(rbsp)
	p := &PPS{SPS: sps}
	var err error
	if p.ID, err = r.UE(); err != nil {
		return nil, err
	}
	if p.SPSID, err = r.UE(); err != nil {
		return nil, err
	}
	if err = readBools(r, &p.DependentSliceSegments, &p.OutputFlagPresent); err != nil {
		return nil, err
	}
	if p.NumExtraSliceHeaderBits, err = readU8(r, 3); err != nil {
		return nil, err
	}
	if err = readBools(r, &p.SignDataHiding, &p.CABACInitPresent); err != nil {
		return nil, err
	}
	if p.NumRefIdxL0DefaultActiveMinus1, err = r.UE(); err != nil {
		return nil, err
	}
	if p.NumRefIdxL1DefaultActiveMinus1, err = r.UE(); err != nil {
		return nil, err
	}
	if _, err = r.SE(); err != nil {
		return nil, err
	}
	if err = readBools(r, &p.ConstrainedIntraPred, &p.TransformSkipEnabled, &p.CUQPDeltaEnabled); err != nil {
		return nil, err
	}
	if p.CUQPDeltaEnabled {
		if _, err = r.UE(); err != nil {
			return nil, err
		}
	}
	if _, err = r.SE(); err != nil {
		return nil, err
	}
	if _, err = r.SE(); err != nil {
		return nil, err
	}
	if err = readBools(r, &p.SliceChromaQPOffsetsPresent, &p.WeightedPred, &p.WeightedBipred); err != nil {
		return nil, err
	}
	if err = r.Skip(1); err != nil { // transquant_bypass_enabled_flag
		return nil, err
	}
	if err = readBools(r, &p.TilesEnabled, &p.EntropyCodingSync); err != nil {
		return nil, err
	}
	if p.TilesEnabled {
		if p.NumTileColumnsMinus1, err = r.UE(); err != nil {
			return nil, err
		}
		if p.NumTileRowsMinus1, err = r.UE(); err != nil {
			return nil, err
		}
		if p.UniformSpacing, err = readBool(r); err != nil {
			return nil, err
		}
		if !p.UniformSpacing {
			p.ColumnWidthMinus1 = make([]uint32, p.NumTileColumnsMinus1)
			for i := range p.ColumnWidthMinus1 {
				if p.ColumnWidthMinus1[i], err = r.UE(); err != nil {
					return nil, err
				}
			}
			p.RowHeightMinus1 = make([]uint32, p.NumTileRowsMinus1)
			for i := range p.RowHeightMinus1 {
				if p.RowHeightMinus1[i], err = r.UE(); err != nil {
					return nil, err
				}
			}
		}
		if p.LoopFilterAcrossTiles, err = readBool(r); err != nil {
			return nil, err
		}
	}
	if p.LoopFilterAcrossSlices, err = readBool(r); err != nil {
		return nil, err
	}
	if p.DeblockingFilterControlPresent, err = readBool(r); err != nil {
		return nil, err
	}
	if p.DeblockingFilterControlPresent {
		if p.DeblockingFilterOverrideEnabled, err = readBool(r); err != nil {
			return nil, err
		}
		if p.DeblockingFilterDisabled, err = readBool(r); err != nil {
			return nil, err
		}
		if !p.DeblockingFilterDisabled {
			if p.PPSBetaOffsetDiv2, err = r.SE(); err != nil {
				return nil, err
			}
			if p.PPSTCOffsetDiv2, err = r.SE(); err != nil {
				return nil, err
			}
		}
	}
	scalingPresent, err := readBool(r)
	if err != nil {
		return nil, err
	}
	if scalingPresent {
		if err = skipScalingList(r); err != nil {
			return nil, err
		}
	}
	if p.ListsModificationPresent, err = readBool(r); err != nil {
		return nil, err
	}
	if p.Log2ParallelMergeLevelMinus2, err = r.UE(); err != nil {
		return nil, err
	}
	if p.SliceSegmentHeaderExtensionPresent, err = readBool(r); err != nil {
		return nil, err
	}
	extensionPresent, err := readBool(r)
	if err != nil {
		return nil, err
	}
	if extensionPresent {
		var ext [4]bool
		for i := range ext {
			if ext[i], err = readBool(r); err != nil {
				return nil, err
			}
		}
		p.RangeExtensionPresent = ext[0]
		p.MultilayerExtensionPresent = ext[1]
		p.ThreeDExtensionPresent = ext[2]
		p.SCCExtensionPresent = ext[3]
		if err = r.Skip(4); err != nil {
			return nil, err
		}
	}
	if p.RangeExtensionPresent {
		if p.TransformSkipEnabled {
			if _, err = r.UE(); err != nil {
				return nil, err
			}
		}
		if err = r.Skip(2); err != nil {
			return nil, err
		}
		if p.ChromaQPOffsetListEnabled, err = readBool(r); err != nil {
			return nil, err
		}
		if p.ChromaQPOffsetListEnabled {
			if _, err = r.UE(); err != nil {
				return nil, err
			}
			var n uint32
			if n, err = r.UE(); err != nil {
				return nil, err
			}
			for i := uint32(0); i <= n; i++ {
				if _, err = r.SE(); err != nil {
					return nil, err
				}
				if _, err = r.SE(); err != nil {
					return nil, err
				}
			}
		}
		if _, err = r.UE(); err != nil {
			return nil, err
		}
		if _, err = r.UE(); err != nil {
			return nil, err
		}
	}
	if p.SCCExtensionPresent {
		if err = parsePPSSCCExtension(r, p, sps); err != nil {
			return nil, err
		}
	}
	p.BitsConsumed = r.Position()
	if p.TilesEnabled {
		if sps != nil {
			if err = p.deriveTileGrid(); err != nil {
				return nil, err
			}
		}
	} else if sps != nil {
		p.ColumnWidth = []uint32{sps.PicWidthInCtbsY}
		p.RowHeight = []uint32{sps.PicHeightInCtbsY}
	}
	return p, nil
}

func parsePPSSCCExtension(r *BitReader, p *PPS, sps *SPS) error {
	if err := r.Skip(2); err != nil {
		return err
	}
	adaptive, err := readBool(r)
	if err != nil {
		return err
	}
	if adaptive {
		if p.SliceActQPOffsetsPresent, err = readBool(r); err != nil {
			return err
		}
		if _, err = r.SE(); err != nil {
			return err
		}
		if _, err = r.SE(); err != nil {
			return err
		}
		if _, err = r.SE(); err != nil {
			return err
		}
	}
	palette, err := readBool(r)
	if err != nil || !palette || sps == nil {
		return err
	}
	n, err := r.UE()
	if err != nil || n == 0 {
		return err
	}
	mono, err := readBool(r)
	if err != nil {
		return err
	}
	lumaDepth, err := r.UE()
	if err != nil {
		return err
	}
	chromaDepth := uint32(0)
	if !mono {
		chromaDepth, err = r.UE()
		if err != nil {
			return err
		}
	}
	components := uint32(3)
	if mono {
		components = 1
	}
	for c := uint32(0); c < components; c++ {
		bits := int(lumaDepth + 8)
		if c > 0 {
			bits = int(chromaDepth + 8)
		}
		for i := uint32(0); i < n; i++ {
			if err = r.Skip(bits); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *PPS) deriveTileGrid() error {
	if p.SPS == nil {
		return errors.New("PPS has no associated SPS")
	}
	cols := p.NumTileColumnsMinus1 + 1
	rows := p.NumTileRowsMinus1 + 1
	if cols > p.SPS.PicWidthInCtbsY || rows > p.SPS.PicHeightInCtbsY {
		return fmt.Errorf("PPS %d: tile grid %dx%d exceeds CTB grid %dx%d",
			p.ID, cols, rows, p.SPS.PicWidthInCtbsY, p.SPS.PicHeightInCtbsY)
	}
	p.ColumnWidth = make([]uint32, cols)
	p.RowHeight = make([]uint32, rows)
	if p.UniformSpacing {
		for i := uint32(0); i < cols; i++ {
			p.ColumnWidth[i] = (i+1)*p.SPS.PicWidthInCtbsY/cols - i*p.SPS.PicWidthInCtbsY/cols
		}
		for j := uint32(0); j < rows; j++ {
			p.RowHeight[j] = (j+1)*p.SPS.PicHeightInCtbsY/rows - j*p.SPS.PicHeightInCtbsY/rows
		}
	} else {
		var used uint32
		for i := uint32(0); i < cols-1; i++ {
			p.ColumnWidth[i] = p.ColumnWidthMinus1[i] + 1
			used += p.ColumnWidth[i]
		}
		if used >= p.SPS.PicWidthInCtbsY {
			return fmt.Errorf("PPS %d: explicit tile columns consume all CTB columns", p.ID)
		}
		p.ColumnWidth[cols-1] = p.SPS.PicWidthInCtbsY - used
		used = 0
		for j := uint32(0); j < rows-1; j++ {
			p.RowHeight[j] = p.RowHeightMinus1[j] + 1
			used += p.RowHeight[j]
		}
		if used >= p.SPS.PicHeightInCtbsY {
			return fmt.Errorf("PPS %d: explicit tile rows consume all CTB rows", p.ID)
		}
		p.RowHeight[rows-1] = p.SPS.PicHeightInCtbsY - used
	}
	return nil
}
