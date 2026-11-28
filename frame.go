package av1

import (
	"fmt"
)

type referenceFrame struct {
	valid            bool
	frameType        FrameType
	width            int
	height           int
	codedWidth       int
	renderWidth      int
	renderHeight     int
	configGeneration uint64
	frameID          uint32
	orderHint        uint32
}

type frameHeader struct {
	frameType         FrameType
	showFrame         bool
	showExisting      bool
	showable          bool
	errorResilient    bool
	frameSizeOverride bool
	refreshFrameFlags uint8
	frameToShow       uint8
	frameID           uint32
	orderHint         uint32
	width             int
	height            int
	codedWidth        int
	renderWidth       int
	renderHeight      int
	refs              [7]uint8
}

func parseFrameHeader(payload []byte, seq *sequenceInfo, refs *[8]referenceFrame,
	temporalID, spatialID uint8) (*frameHeader, error) {
	r := newBitReader(payload)
	h := &frameHeader{showFrame: true}

	if !seq.reducedStillPicture {
		h.showExisting = r.flag()
		if h.showExisting {
			h.frameToShow = uint8(r.bits(3))
			if seq.decoderModel && !seq.equalPictureInterval {
				r.bits(seq.framePresentationBits)
			}
			if seq.frameIDNumbers {
				h.frameID = r.bits(seq.frameIDBits)
			}
			ref := refs[h.frameToShow]
			if !ref.valid {
				return h, fmt.Errorf("show_existing_frame references invalid slot %d", h.frameToShow)
			}
			h.frameType = ref.frameType
			h.width = ref.width
			h.height = ref.height
			h.codedWidth = ref.codedWidth
			h.renderWidth = ref.renderWidth
			h.renderHeight = ref.renderHeight
			return h, r.done()
		}
		h.frameType = FrameType(r.bits(2))
		h.showFrame = r.flag()
	} else {
		h.frameType = FrameKey
	}

	if h.showFrame && seq.decoderModel && !seq.equalPictureInterval {
		r.bits(seq.framePresentationBits)
	}
	if !h.showFrame {
		h.showable = r.flag()
	}
	if h.frameType == FrameSwitch || (h.frameType == FrameKey && h.showFrame) {
		h.errorResilient = true
	} else {
		h.errorResilient = r.flag()
	}

	r.flag() // disable_cdf_update
	allowScreenContentTools := seq.screenContentTools == 1
	if seq.screenContentTools == selectScreenContentTools {
		allowScreenContentTools = r.flag()
	}
	if allowScreenContentTools && seq.integerMV == selectIntegerMV {
		r.flag() // force_integer_mv
	}
	if seq.frameIDNumbers {
		h.frameID = r.bits(seq.frameIDBits)
	}

	if !seq.reducedStillPicture {
		if h.frameType == FrameSwitch {
			h.frameSizeOverride = true
		} else {
			h.frameSizeOverride = r.flag()
		}
	}
	if seq.orderHint {
		h.orderHint = r.bits(seq.orderHintBits)
	}

	intra := h.frameType == FrameKey || h.frameType == FrameIntraOnly
	if !intra && !h.errorResilient {
		r.bits(3) // primary_ref_frame
	}
	if seq.decoderModel {
		present := r.flag()
		if present {
			for _, op := range seq.operatingPoints {
				if !op.decoderModelPresent {
					continue
				}
				inTemporal := (op.idc>>temporalID)&1 != 0
				inSpatial := (op.idc>>(spatialID+8))&1 != 0
				if op.idc == 0 || (inTemporal && inSpatial) {
					r.bits(seq.bufferRemovalBits)
				}
			}
		}
	}

	if h.frameType == FrameSwitch || (h.frameType == FrameKey && h.showFrame) {
		h.refreshFrameFlags = 0xff
	} else {
		h.refreshFrameFlags = uint8(r.bits(8))
	}
	if (!intra || h.refreshFrameFlags != 0xff) && seq.orderHint && h.errorResilient {
		for i := 0; i < 8; i++ {
			r.bits(seq.orderHintBits)
		}
	}

	if intra {
		if err := parseFrameSize(r, seq, h); err != nil {
			return h, err
		}
		if err := parseRenderSize(r, h); err != nil {
			return h, err
		}
		return h, r.done()
	}

	shortSignaling := false
	if seq.orderHint {
		shortSignaling = r.flag()
		if shortSignaling {
			h.refs[0] = uint8(r.bits(3))
			h.refs[3] = uint8(r.bits(3))
			setFrameRefs(seq, h, refs)
		}
	}
	for i := 0; i < 7; i++ {
		if !shortSignaling {
			h.refs[i] = uint8(r.bits(3))
		}
		if seq.frameIDNumbers {
			r.bits(seq.deltaFrameIDBits)
		}
	}

	if h.frameSizeOverride && !h.errorResilient {
		if err := parseFrameSizeWithRefs(r, seq, h, refs); err != nil {
			return h, err
		}
	} else {
		if err := parseFrameSize(r, seq, h); err != nil {
			return h, err
		}
		if err := parseRenderSize(r, h); err != nil {
			return h, err
		}
	}
	return h, r.done()
}

func parseFrameSize(r *bitReader, seq *sequenceInfo, h *frameHeader) error {
	if h.frameSizeOverride {
		h.width = int(r.bits(seq.widthBits)) + 1
		h.height = int(r.bits(seq.heightBits)) + 1
	} else {
		h.width = seq.maxWidth
		h.height = seq.maxHeight
	}
	if h.width > seq.maxWidth || h.height > seq.maxHeight {
		return fmt.Errorf("frame size %dx%d exceeds sequence maximum %dx%d",
			h.width, h.height, seq.maxWidth, seq.maxHeight)
	}
	return parseSuperres(r, seq, h)
}

func parseFrameSizeWithRefs(r *bitReader, seq *sequenceInfo, h *frameHeader,
	refs *[8]referenceFrame) error {
	for i := 0; i < 7; i++ {
		if !r.flag() {
			continue
		}
		ref := refs[h.refs[i]]
		if !ref.valid {
			return fmt.Errorf("frame size references invalid slot %d", h.refs[i])
		}
		h.width = ref.width
		h.height = ref.height
		h.codedWidth = ref.codedWidth
		h.renderWidth = ref.renderWidth
		h.renderHeight = ref.renderHeight
		return parseSuperres(r, seq, h)
	}
	if err := parseFrameSize(r, seq, h); err != nil {
		return err
	}
	return parseRenderSize(r, h)
}

func parseSuperres(r *bitReader, seq *sequenceInfo, h *frameHeader) error {
	if seq.superres && r.flag() {
		denom := 9 + int(r.bits(3))
		h.codedWidth = max((h.width*8+denom/2)/denom, min(16, h.width))
	} else {
		h.codedWidth = h.width
	}
	return r.done()
}

func parseRenderSize(r *bitReader, h *frameHeader) error {
	if r.flag() {
		h.renderWidth = int(r.bits(16)) + 1
		h.renderHeight = int(r.bits(16)) + 1
	} else {
		h.renderWidth = h.width
		h.renderHeight = h.height
	}
	return r.done()
}

func setFrameRefs(seq *sequenceInfo, h *frameHeader, refs *[8]referenceFrame) {
	idx := [7]int{-1, -1, -1, -1, -1, -1, -1}
	idx[0] = int(h.refs[0])
	idx[3] = int(h.refs[3])
	var used [8]bool
	used[idx[0]] = true
	used[idx[3]] = true

	curHint := 1 << (seq.orderHintBits - 1)
	var shifted [8]int
	for i := range refs {
		shifted[i] = curHint + relativeDist(seq, refs[i].orderHint, h.orderHint)
	}
	latest := shifted[idx[0]]
	earliest := shifted[idx[3]]

	pick := func(wantAbove bool, initial int) int {
		best := -1
		for i, hint := range shifted {
			if used[i] {
				continue
			}
			if wantAbove {
				if hint < curHint || (best >= 0 && hint < initial) {
					continue
				}
			} else {
				if hint >= curHint || (best >= 0 && hint >= initial) {
					continue
				}
			}
			best = i
			initial = hint
		}
		return best
	}

	if ref := pick(true, latest); ref >= 0 {
		idx[6] = ref
		latest = shifted[ref]
		used[ref] = true
	}
	if ref := pick(false, earliest); ref >= 0 {
		idx[4] = ref
		earliest = shifted[ref]
		used[ref] = true
	}
	if ref := pick(false, earliest); ref >= 0 {
		idx[5] = ref
		earliest = shifted[ref]
		used[ref] = true
	}

	for _, refFrame := range []int{1, 2, 4, 5, 6} {
		if idx[refFrame] >= 0 {
			continue
		}
		best := -1
		for i, hint := range shifted {
			if used[i] || hint >= curHint {
				continue
			}
			if best < 0 || hint >= latest {
				best = i
				latest = hint
			}
		}
		if best >= 0 {
			idx[refFrame] = best
			used[best] = true
		}
	}

	fallback := 0
	for i := 1; i < len(shifted); i++ {
		if shifted[i] < shifted[fallback] {
			fallback = i
		}
	}
	for i := range idx {
		if idx[i] < 0 {
			idx[i] = fallback
		}
		h.refs[i] = uint8(idx[i])
	}
}

func relativeDist(seq *sequenceInfo, a, b uint32) int {
	if !seq.orderHint {
		return 0
	}
	diff := int(a) - int(b)
	m := 1 << (seq.orderHintBits - 1)
	return (diff & (m - 1)) - (diff & m)
}
