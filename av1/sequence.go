package av1

import (
	"fmt"

	"av1grain/internal/bitio"
)

const adaptiveBoolean = 2

type OperatingPoint struct {
	IDC                 uint16 `json:"idc"`
	Level               uint8  `json:"level"`
	DecoderModelParam   bool   `json:"decoder_model_param"`
	InitialDisplayDelay uint8  `json:"initial_display_delay"`
}

type SequenceHeader struct {
	Profile                 uint8            `json:"profile"`
	StillPicture            bool             `json:"still_picture"`
	ReducedStillPicture     bool             `json:"reduced_still_picture_header"`
	TimingInfoPresent       bool             `json:"timing_info_present"`
	EqualPictureInterval    bool             `json:"equal_picture_interval"`
	DecoderModelInfoPresent bool             `json:"decoder_model_info_present"`
	DisplayModelInfoPresent bool             `json:"display_model_info_present"`
	OperatingPoints         []OperatingPoint `json:"operating_points"`
	WidthBits               int              `json:"width_bits"`
	HeightBits              int              `json:"height_bits"`
	MaxWidth                int              `json:"max_width"`
	MaxHeight               int              `json:"max_height"`
	FrameIDNumbersPresent   bool             `json:"frame_id_numbers_present"`
	DeltaFrameIDBits        int              `json:"delta_frame_id_bits"`
	FrameIDBits             int              `json:"frame_id_bits"`
	Superblock128           bool             `json:"use_128x128_superblock"`
	WarpedMotion            bool             `json:"enable_warped_motion"`
	OrderHint               bool             `json:"enable_order_hint"`
	RefFrameMVs             bool             `json:"enable_ref_frame_mvs"`
	ScreenContentTools      uint8            `json:"screen_content_tools"`
	ForceIntegerMV          uint8            `json:"force_integer_mv"`
	OrderHintBits           int              `json:"order_hint_bits"`
	SuperRes                bool             `json:"enable_superres"`
	CDEF                    bool             `json:"enable_cdef"`
	Restoration             bool             `json:"enable_restoration"`
	HighBitDepth            bool             `json:"high_bitdepth"`
	BitDepth                int              `json:"bit_depth"`
	Monochrome              bool             `json:"monochrome"`
	ColorDescriptionPresent bool             `json:"color_description_present"`
	ColorPrimaries          uint8            `json:"color_primaries"`
	TransferCharacteristics uint8            `json:"transfer_characteristics"`
	MatrixCoefficients      uint8            `json:"matrix_coefficients"`
	ColorRange              uint8            `json:"color_range"`
	SubsamplingX            bool             `json:"subsampling_x"`
	SubsamplingY            bool             `json:"subsampling_y"`
	ChromaSamplePosition    uint8            `json:"chroma_sample_position"`
	SeparateUVDeltaQ        bool             `json:"separate_uv_delta_q"`
	FilmGrainParamsPresent  bool             `json:"film_grain_params_present"`

	BufferRemovalDelayLength     int `json:"-"`
	FramePresentationDelayLength int `json:"-"`
	GrainFlagBit                 int `json:"grain_flag_bit"`
	HeaderBits                   int `json:"header_bits"`
}

func ParseSequenceHeader(payload []byte) (*SequenceHeader, error) {
	r := bitio.NewReader(payload)
	seq := &SequenceHeader{}
	seq.Profile = uint8(r.Bits(3))
	if seq.Profile > 2 {
		return nil, fmt.Errorf("invalid seq_profile %d", seq.Profile)
	}
	seq.StillPicture = r.Bit() != 0
	seq.ReducedStillPicture = r.Bit() != 0
	if seq.ReducedStillPicture && !seq.StillPicture {
		return nil, fmt.Errorf("reduced_still_picture_header without still_picture")
	}
	if err := parseSequenceTiming(r, seq); err != nil {
		return nil, err
	}

	seq.WidthBits = int(r.Bits(4)) + 1
	seq.HeightBits = int(r.Bits(4)) + 1
	seq.MaxWidth = int(r.Bits(seq.WidthBits)) + 1
	seq.MaxHeight = int(r.Bits(seq.HeightBits)) + 1
	if !seq.ReducedStillPicture && r.Bit() != 0 {
		seq.FrameIDNumbersPresent = true
		seq.DeltaFrameIDBits = int(r.Bits(4)) + 2
		seq.FrameIDBits = int(r.Bits(3)) + seq.DeltaFrameIDBits + 1
	}
	parseSequenceFeatures(r, seq)
	if err := parseSequenceColor(r, seq); err != nil {
		return nil, err
	}
	seq.GrainFlagBit = r.Position()
	seq.FilmGrainParamsPresent = r.Bit() != 0
	if err := r.CheckTrailingBits(); err != nil {
		return nil, err
	}
	seq.HeaderBits = r.Position()
	return seq, r.Err()
}

func parseSequenceTiming(r *bitio.Reader, seq *SequenceHeader) error {
	if seq.ReducedStillPicture {
		_ = r.Bits(5)
		seq.OperatingPoints = []OperatingPoint{{
			Level:               uint8(r.Bits(5)),
			InitialDisplayDelay: 10,
		}}
		return r.Err()
	}
	seq.TimingInfoPresent = r.Bit() != 0
	if seq.TimingInfoPresent {
		_ = r.Bits(32)
		_ = r.Bits(32)
		seq.EqualPictureInterval = r.Bit() != 0
		if seq.EqualPictureInterval {
			if err := readVLC(r); err != nil {
				return err
			}
		}
		seq.DecoderModelInfoPresent = r.Bit() != 0
		if seq.DecoderModelInfoPresent {
			_ = r.Bits(5)
			_ = r.Bits(32)
			seq.BufferRemovalDelayLength = int(r.Bits(5)) + 1
			seq.FramePresentationDelayLength = int(r.Bits(5)) + 1
		}
	}
	seq.DisplayModelInfoPresent = r.Bit() != 0
	count := int(r.Bits(5)) + 1
	for range count {
		op := OperatingPoint{}
		op.IDC = uint16(r.Bits(12))
		level := uint8(r.Bits(5))
		op.Level = level
		if level > 7 {
			_ = r.Bit()
		}
		if seq.DecoderModelInfoPresent {
			op.DecoderModelParam = r.Bit() != 0
			if op.DecoderModelParam {
				_ = r.Bits(seq.BufferRemovalDelayLength)
				_ = r.Bits(seq.BufferRemovalDelayLength)
				_ = r.Bit()
			}
		}
		if seq.DisplayModelInfoPresent {
			if r.Bit() != 0 {
				op.InitialDisplayDelay = uint8(r.Bits(4)) + 1
			} else {
				op.InitialDisplayDelay = 10
			}
		} else {
			op.InitialDisplayDelay = 10
		}
		seq.OperatingPoints = append(seq.OperatingPoints, op)
	}
	return r.Err()
}

func parseSequenceFeatures(r *bitio.Reader, seq *SequenceHeader) {
	seq.Superblock128 = r.Bit() != 0
	_ = r.Bit()
	_ = r.Bit()
	if seq.ReducedStillPicture {
		seq.ScreenContentTools = adaptiveBoolean
		seq.ForceIntegerMV = adaptiveBoolean
	} else {
		_ = r.Bit() // enable_interintra_compound
		_ = r.Bit() // enable_masked_compound
		seq.WarpedMotion = r.Bit() != 0
		_ = r.Bit() // enable_dual_filter
		seq.OrderHint = r.Bit() != 0
		if seq.OrderHint {
			_ = r.Bit()
			seq.RefFrameMVs = r.Bit() != 0
		}
		if r.Bit() != 0 {
			seq.ScreenContentTools = adaptiveBoolean
		} else {
			seq.ScreenContentTools = uint8(r.Bit())
		}
		if seq.ScreenContentTools != 0 {
			if r.Bit() != 0 {
				seq.ForceIntegerMV = adaptiveBoolean
			} else {
				seq.ForceIntegerMV = uint8(r.Bit())
			}
		}
		if seq.OrderHint {
			seq.OrderHintBits = int(r.Bits(3)) + 1
		}
	}
	seq.SuperRes = r.Bit() != 0
	seq.CDEF = r.Bit() != 0
	seq.Restoration = r.Bit() != 0
}

func parseSequenceColor(r *bitio.Reader, seq *SequenceHeader) error {
	seq.BitDepth = 8
	seq.HighBitDepth = r.Bit() != 0
	if seq.Profile == 2 && seq.HighBitDepth {
		if r.Bit() != 0 {
			seq.BitDepth = 12
		} else {
			seq.BitDepth = 10
		}
	} else if seq.HighBitDepth {
		seq.BitDepth = 10
	}
	if seq.Profile != 1 {
		seq.Monochrome = r.Bit() != 0
	}
	seq.ColorDescriptionPresent = r.Bit() != 0
	if seq.ColorDescriptionPresent {
		seq.ColorPrimaries = uint8(r.Bits(8))
		seq.TransferCharacteristics = uint8(r.Bits(8))
		seq.MatrixCoefficients = uint8(r.Bits(8))
	}
	if seq.Monochrome {
		seq.ColorRange = uint8(r.Bit())
		seq.SubsamplingX, seq.SubsamplingY = true, true
	} else if seq.ColorPrimaries == 1 && seq.TransferCharacteristics == 13 && seq.MatrixCoefficients == 0 {
		seq.ColorRange = 1
	} else {
		seq.ColorRange = uint8(r.Bit())
		switch seq.Profile {
		case 0:
			seq.SubsamplingX, seq.SubsamplingY = true, true
		case 1:
		case 2:
			if seq.BitDepth == 12 {
				seq.SubsamplingX = r.Bit() != 0
				if seq.SubsamplingX {
					seq.SubsamplingY = r.Bit() != 0
				}
			} else {
				seq.SubsamplingX = true
			}
		default:
			return fmt.Errorf("invalid seq_profile %d", seq.Profile)
		}
		if seq.SubsamplingX && seq.SubsamplingY {
			seq.ChromaSamplePosition = uint8(r.Bits(2))
		}
	}
	if !seq.Monochrome {
		seq.SeparateUVDeltaQ = r.Bit() != 0
	}
	return r.Err()
}

func readVLC(r *bitio.Reader) error {
	n := 0
	for r.Bit() == 0 {
		n++
		if n == 32 {
			return fmt.Errorf("invalid vlc")
		}
	}
	if n > 0 {
		_ = r.Bits(n)
	}
	return r.Err()
}
