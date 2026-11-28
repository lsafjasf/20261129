package av1prefix

import "fmt"

const (
	selectScreenContentTools = 2
	selectIntegerMV          = 2
)

type sequenceInfo struct {
	Present                     bool
	OBUID                       string
	Profile                     uint8
	ReducedStillPictureHeader   bool
	FrameWidthBits              int
	FrameHeightBits             int
	MaxFrameWidth               int
	MaxFrameHeight              int
	FrameIDNumbersPresent       bool
	FrameIDLength               int
	DeltaFrameIDLength          int
	Use128x128Superblock        bool
	EnableOrderHint             bool
	EnableInterintraCompound    bool
	EnableMaskedCompound        bool
	EnableWarpedMotion          bool
	EnableDualFilter            bool
	OrderHintBits               int
	EnableRefFrameMVS           bool
	EnableSuperres              bool
	EnableCDEF                  bool
	EnableRestoration           bool
	FilmGrainParamsPresent      bool
	NumPlanes                   int
	Monochrome                  bool
	SeparateUVDQ                bool
	SubsamplingX                bool
	SubsamplingY                bool
	BitDepth                    int
	SeqForceScreenContentTools  uint8
	SeqForceIntegerMV           uint8
	DecoderModelInfoPresent     bool
	EqualPictureInterval        bool
	BufferDelayLength           int
	BufferRemovalTimeLength     int
	FramePresentationTimeLength int
	OperatingPointCount         int
	OperatingPointIDC           []uint16
	DecoderModelPresent         []bool
}

func parseSequenceHeader(id string, payload []byte) (*sequenceInfo, error) {
	r := newBitReader(payload)
	info := &sequenceInfo{Present: true, OBUID: id}

	profile, err := r.read(3)
	if err != nil {
		return nil, err
	}
	info.Profile = uint8(profile)
	if _, err = r.read(1); err != nil { // still_picture
		return nil, err
	}
	reduced, err := r.bit()
	if err != nil {
		return nil, err
	}
	info.ReducedStillPictureHeader = reduced == 1

	if info.ReducedStillPictureHeader {
		info.OperatingPointCount = 1
		info.OperatingPointIDC = []uint16{0}
		info.DecoderModelPresent = []bool{false}
		if err = r.skip(5); err != nil { // seq_level_idx
			return nil, err
		}
	} else {
		if err = parseSequenceTiming(r, info); err != nil {
			return nil, err
		}
	}

	widthBits, err := r.read(4)
	if err != nil {
		return nil, err
	}
	heightBits, err := r.read(4)
	if err != nil {
		return nil, err
	}
	info.FrameWidthBits = int(widthBits) + 1
	info.FrameHeightBits = int(heightBits) + 1
	width, err := r.read(info.FrameWidthBits)
	if err != nil {
		return nil, err
	}
	height, err := r.read(info.FrameHeightBits)
	if err != nil {
		return nil, err
	}
	info.MaxFrameWidth = int(width) + 1
	info.MaxFrameHeight = int(height) + 1

	if !info.ReducedStillPictureHeader {
		present, err := r.bit()
		if err != nil {
			return nil, err
		}
		info.FrameIDNumbersPresent = present == 1
		if info.FrameIDNumbersPresent {
			delta, err := r.read(4)
			if err != nil {
				return nil, err
			}
			additional, err := r.read(3)
			if err != nil {
				return nil, err
			}
			info.DeltaFrameIDLength = int(delta) + 2
			info.FrameIDLength = int(additional) + info.DeltaFrameIDLength + 1
		}
	}

	use128, err := r.bit()
	if err != nil {
		return nil, err
	}
	info.Use128x128Superblock = use128 == 1
	if err = r.skip(2); err != nil { // filter intra, intra edge filter
		return nil, err
	}

	if info.ReducedStillPictureHeader {
		info.SeqForceScreenContentTools = selectScreenContentTools
		info.SeqForceIntegerMV = selectIntegerMV
	} else {
		if err = parseSequenceTools(r, info); err != nil {
			return nil, err
		}
	}

	superres, err := r.bit()
	if err != nil {
		return nil, err
	}
	cdef, err := r.bit()
	if err != nil {
		return nil, err
	}
	restoration, err := r.bit()
	if err != nil {
		return nil, err
	}
	info.EnableSuperres = superres == 1
	info.EnableCDEF = cdef == 1
	info.EnableRestoration = restoration == 1

	if err = parseColorConfig(r, info); err != nil {
		return nil, err
	}
	filmGrain, err := r.bit()
	if err != nil {
		return nil, err
	}
	info.FilmGrainParamsPresent = filmGrain == 1
	return info, nil
}

func parseSequenceTiming(r *bitReader, info *sequenceInfo) error {
	timingPresent, err := r.bit()
	if err != nil {
		return err
	}
	if timingPresent == 1 {
		if err = r.skip(64); err != nil { // num_units_in_display_tick, time_scale
			return err
		}
		equal, err := r.bit()
		if err != nil {
			return err
		}
		info.EqualPictureInterval = equal == 1
		if info.EqualPictureInterval {
			_, err := r.uvlc()
			if err != nil {
				return err
			}
		}
		modelPresent, err := r.bit()
		if err != nil {
			return err
		}
		info.DecoderModelInfoPresent = modelPresent == 1
		if info.DecoderModelInfoPresent {
			bufferDelay, err := r.read(5)
			if err != nil {
				return err
			}
			info.BufferDelayLength = int(bufferDelay) + 1
			if err = r.skip(32); err != nil { // num_units_in_decoding_tick
				return err
			}
			removal, err := r.read(5)
			if err != nil {
				return err
			}
			presentation, err := r.read(5)
			if err != nil {
				return err
			}
			info.BufferRemovalTimeLength = int(removal) + 1
			info.FramePresentationTimeLength = int(presentation) + 1
		}
	}

	initialDisplayDelay, err := r.bit()
	if err != nil {
		return err
	}
	opCount, err := r.read(5)
	if err != nil {
		return err
	}
	info.OperatingPointCount = int(opCount) + 1
	info.OperatingPointIDC = make([]uint16, info.OperatingPointCount)
	info.DecoderModelPresent = make([]bool, info.OperatingPointCount)

	for i := 0; i < info.OperatingPointCount; i++ {
		idc, err := r.read(12)
		if err != nil {
			return err
		}
		info.OperatingPointIDC[i] = uint16(idc)
		level, err := r.read(5)
		if err != nil {
			return err
		}
		if level > 7 {
			if err = r.skip(1); err != nil { // seq_tier
				return err
			}
		}
		if info.DecoderModelInfoPresent {
			present, err := r.bit()
			if err != nil {
				return err
			}
			info.DecoderModelPresent[i] = present == 1
			if present == 1 {
				if err = r.skip(2*info.BufferDelayLength + 1); err != nil {
					return err
				}
			}
		}
		if initialDisplayDelay == 1 {
			present, err := r.bit()
			if err != nil {
				return err
			}
			if present == 1 {
				if err = r.skip(4); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func parseSequenceTools(r *bitReader, info *sequenceInfo) error {
	flags := make([]uint8, 4)
	for i := range flags {
		value, err := r.bit()
		if err != nil {
			return err
		}
		flags[i] = value
	}
	info.EnableInterintraCompound = flags[0] == 1
	info.EnableMaskedCompound = flags[1] == 1
	info.EnableWarpedMotion = flags[2] == 1
	info.EnableDualFilter = flags[3] == 1
	orderHint, err := r.bit()
	if err != nil {
		return err
	}
	info.EnableOrderHint = orderHint == 1
	if info.EnableOrderHint {
		if err = r.skip(1); err != nil { // jnt_comp
			return err
		}
		refMVS, err := r.bit()
		if err != nil {
			return err
		}
		info.EnableRefFrameMVS = refMVS == 1
	}

	chooseScreen, err := r.bit()
	if err != nil {
		return err
	}
	if chooseScreen == 1 {
		info.SeqForceScreenContentTools = selectScreenContentTools
	} else {
		force, err := r.bit()
		if err != nil {
			return err
		}
		info.SeqForceScreenContentTools = force
	}
	if info.SeqForceScreenContentTools > 0 {
		chooseMV, err := r.bit()
		if err != nil {
			return err
		}
		if chooseMV == 1 {
			info.SeqForceIntegerMV = selectIntegerMV
		} else {
			force, err := r.bit()
			if err != nil {
				return err
			}
			info.SeqForceIntegerMV = force
		}
	} else {
		info.SeqForceIntegerMV = selectIntegerMV
	}
	if info.EnableOrderHint {
		bitsMinus1, err := r.read(3)
		if err != nil {
			return err
		}
		info.OrderHintBits = int(bitsMinus1) + 1
	}
	return nil
}

func (s *sequenceInfo) validate() error {
	if s == nil || !s.Present {
		return fmt.Errorf("frame encountered before sequence header")
	}
	return nil
}

func parseColorConfig(r *bitReader, info *sequenceInfo) error {
	highBitdepth, err := r.bit()
	if err != nil {
		return err
	}
	bitDepth := 8
	twelveBit := false
	if info.Profile == 2 && highBitdepth == 1 {
		value, err := r.bit()
		if err != nil {
			return err
		}
		twelveBit = value == 1
		if twelveBit {
			bitDepth = 12
		} else {
			bitDepth = 10
		}
	} else if highBitdepth == 1 {
		bitDepth = 10
	}
	info.BitDepth = bitDepth

	if info.Profile != 1 {
		mono, err := r.bit()
		if err != nil {
			return err
		}
		info.Monochrome = mono == 1
	}
	if info.Monochrome {
		info.NumPlanes = 1
	} else {
		info.NumPlanes = 3
	}

	descriptionPresent, err := r.bit()
	if err != nil {
		return err
	}
	var colorPrimaries, transferCharacteristics, matrixCoefficients uint64
	if descriptionPresent == 1 {
		if colorPrimaries, err = r.read(8); err != nil {
			return err
		}
		if transferCharacteristics, err = r.read(8); err != nil {
			return err
		}
		if matrixCoefficients, err = r.read(8); err != nil {
			return err
		}
	}
	if info.Monochrome {
		if _, err = r.bit(); err != nil { // color_range
			return err
		}
		info.SubsamplingX, info.SubsamplingY = true, true
		info.SeparateUVDQ = false
		return nil
	}
	if colorPrimaries == 1 && transferCharacteristics == 13 && matrixCoefficients == 0 {
		info.SubsamplingX, info.SubsamplingY = false, false
	} else {
		if _, err = r.bit(); err != nil { // color_range
			return err
		}
		switch info.Profile {
		case 0:
			info.SubsamplingX, info.SubsamplingY = true, true
		case 1:
			info.SubsamplingX, info.SubsamplingY = false, false
		default:
			if bitDepth == 12 {
				x, err := r.bit()
				if err != nil {
					return err
				}
				info.SubsamplingX = x == 1
				if info.SubsamplingX {
					y, err := r.bit()
					if err != nil {
						return err
					}
					info.SubsamplingY = y == 1
				}
			} else {
				info.SubsamplingX, info.SubsamplingY = true, false
			}
		}
		if info.SubsamplingX && info.SubsamplingY {
			if err = r.skip(2); err != nil { // chroma_sample_position
				return err
			}
		}
	}
	separate, err := r.bit()
	if err != nil {
		return err
	}
	info.SeparateUVDQ = separate == 1
	return nil
}
