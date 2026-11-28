package av1

import (
	"fmt"
)

const (
	selectScreenContentTools = 2
	selectIntegerMV          = 2
)

type operatingPoint struct {
	idc                 uint16
	decoderModelPresent bool
}

type sequenceInfo struct {
	profile               uint8
	reducedStillPicture   bool
	maxWidth              int
	maxHeight             int
	widthBits             int
	heightBits            int
	frameIDNumbers        bool
	frameIDBits           int
	deltaFrameIDBits      int
	decoderModel          bool
	equalPictureInterval  bool
	bufferRemovalBits     int
	framePresentationBits int
	operatingPoints       []operatingPoint
	orderHint             bool
	orderHintBits         int
	screenContentTools    uint8
	integerMV             uint8
	superres              bool
	raw                   []byte
}

func parseSequenceHeader(payload []byte) (*sequenceInfo, error) {
	r := newBitReader(payload)
	seq := &sequenceInfo{raw: append([]byte(nil), payload...)}
	seq.profile = uint8(r.bits(3))
	if seq.profile > 2 {
		return nil, fmt.Errorf("invalid seq_profile %d", seq.profile)
	}
	r.flag() // still_picture
	seq.reducedStillPicture = r.flag()

	if seq.reducedStillPicture {
		r.bits(5) // seq_level_idx[0]
		seq.screenContentTools = selectScreenContentTools
		seq.integerMV = selectIntegerMV
	} else {
		if r.flag() { // timing_info_present_flag
			r.bits(32) // num_units_in_display_tick
			r.bits(32) // time_scale
			seq.equalPictureInterval = r.flag()
			if seq.equalPictureInterval {
				r.uv() // num_ticks_per_picture_minus_1
			}
			seq.decoderModel = r.flag()
			if seq.decoderModel {
				seq.bufferRemovalBits = int(r.bits(5)) + 1
				r.bits(32) // num_units_in_decoding_tick
				r.bits(5)  // buffer_removal_time_length_minus_1
				seq.framePresentationBits = int(r.bits(5)) + 1
			}
		}
		initialDisplayDelay := r.flag()
		opCount := int(r.bits(5)) + 1
		seq.operatingPoints = make([]operatingPoint, 0, opCount)
		for i := 0; i < opCount; i++ {
			op := operatingPoint{idc: uint16(r.bits(12))}
			level := int(r.bits(5))
			if level > 7 {
				r.flag() // seq_tier
			}
			if seq.decoderModel {
				op.decoderModelPresent = r.flag()
				if op.decoderModelPresent {
					r.bits(seq.bufferRemovalBits)
					r.bits(seq.bufferRemovalBits)
					r.flag()
				}
			}
			if initialDisplayDelay && r.flag() {
				r.bits(4)
			}
			seq.operatingPoints = append(seq.operatingPoints, op)
		}
	}

	seq.widthBits = int(r.bits(4)) + 1
	seq.heightBits = int(r.bits(4)) + 1
	seq.maxWidth = int(r.bits(seq.widthBits)) + 1
	seq.maxHeight = int(r.bits(seq.heightBits)) + 1

	if !seq.reducedStillPicture {
		seq.frameIDNumbers = r.flag()
		if seq.frameIDNumbers {
			seq.deltaFrameIDBits = int(r.bits(4)) + 2
			additional := int(r.bits(3)) + 1
			seq.frameIDBits = seq.deltaFrameIDBits + additional
		}
	}

	r.flag() // use_128x128_superblock
	r.flag() // enable_filter_intra
	r.flag() // enable_intra_edge_filter
	if !seq.reducedStillPicture {
		r.flag() // enable_interintra_compound
		r.flag() // enable_masked_compound
		r.flag() // enable_warped_motion
		r.flag() // enable_dual_filter
		seq.orderHint = r.flag()
		if seq.orderHint {
			r.flag() // enable_jnt_comp
			r.flag() // enable_ref_frame_mvs
		}
		chooseSCT := r.flag()
		if chooseSCT {
			seq.screenContentTools = selectScreenContentTools
		} else {
			seq.screenContentTools = uint8(r.bits(1))
		}
		if seq.screenContentTools > 0 {
			chooseIntegerMV := r.flag()
			if chooseIntegerMV {
				seq.integerMV = selectIntegerMV
			} else {
				seq.integerMV = uint8(r.bits(1))
			}
		} else {
			seq.integerMV = selectIntegerMV
		}
		if seq.orderHint {
			seq.orderHintBits = int(r.bits(3)) + 1
		}
	}
	seq.superres = r.flag()
	r.flag() // enable_cdef
	r.flag() // enable_restoration
	if err := r.done(); err != nil {
		return nil, fmt.Errorf("sequence header: %w", err)
	}
	return seq, nil
}

func (s *sequenceInfo) parameterSet(generation uint64) ParameterSet {
	return ParameterSet{
		Generation: generation,
		Hash:       sequenceHash(s.raw),
		MaxWidth:   s.maxWidth,
		MaxHeight:  s.maxHeight,
		Data:       append([]byte(nil), s.raw...),
	}
}
