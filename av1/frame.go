package av1

import (
	"fmt"

	"av1grain/internal/bitio"
)

func parseFrameHeader(payload []byte, seq *SequenceHeader, refs *[8]RefFrame,
	obu *OBU, index int) (*FrameHeader, error) {
	r := bitio.NewReader(payload)
	hdr := &FrameHeader{
		Index:           index,
		OBUIndex:        0,
		OBUType:         obu.Type,
		TemporalID:      obu.TemporalID,
		SpatialID:       obu.SpatialID,
		PrimaryRefFrame: 7,
	}
	if !seq.ReducedStillPicture && r.Bit() != 0 {
		hdr.ShowExistingFrame = true
		hdr.ExistingFrameIdx = int(r.Bits(3))
		if seq.DecoderModelInfoPresent && !seq.EqualPictureInterval {
			_ = r.Bits(seq.FramePresentationDelayLength)
		}
		if seq.FrameIDNumbersPresent {
			hdr.FrameID = uint32(r.Bits(seq.FrameIDBits))
		}
		if err := r.Err(); err != nil {
			return nil, err
		}
		ref := refs[hdr.ExistingFrameIdx]
		if !ref.Valid {
			return nil, fmt.Errorf("show_existing_frame references empty slot %d", hdr.ExistingFrameIdx)
		}
		hdr.FrameType = ref.FrameType
		hdr.FrameOffset = ref.FrameOffset
		hdr.Width = ref.Width
		hdr.Height = ref.Height
		hdr.RenderWidth = ref.RenderWidth
		hdr.RenderHeight = ref.RenderHeight
		if seq.FilmGrainParamsPresent && ref.FilmGrain != nil {
			hdr.FilmGrain = ref.FilmGrain.clone()
			hdr.GrainSignaled = true
			hdr.GrainInherited = true
			slot := hdr.ExistingFrameIdx
			source := ref.Index
			hdr.GrainRefSlot = &slot
			hdr.GrainSourceFrame = &source
		}
		hdr.HeaderBits = r.Position()
		hdr.HeaderBytes = (r.Position() + 7) / 8
		hdr.OBUPayloadBytes = len(payload)
		if obu.Type != OBUFrame {
			if err := r.CheckTrailingBits(); err != nil {
				return nil, err
			}
			hdr.TrailingBits = r.Position() - hdr.HeaderBits
			hdr.HeaderBytes = (hdr.HeaderBits + 7) / 8
		}
		return hdr, nil
	}

	if seq.ReducedStillPicture {
		hdr.FrameType = FrameKey
		hdr.ShowFrame = true
	} else {
		hdr.FrameType = FrameType(r.Bits(2))
		hdr.ShowFrame = r.Bit() != 0
	}
	if hdr.ShowFrame {
		if seq.DecoderModelInfoPresent && !seq.EqualPictureInterval {
			_ = r.Bits(seq.FramePresentationDelayLength)
		}
		hdr.ShowableFrame = hdr.FrameType != FrameKey
	} else {
		hdr.ShowableFrame = r.Bit() != 0
	}
	hdr.ErrorResilient = (hdr.FrameType == FrameKey && hdr.ShowFrame) ||
		(hdr.FrameType == FrameSwitch) || seq.ReducedStillPicture || r.Bit() != 0
	hdr.DisableCDFUpdate = r.Bit() != 0
	hdr.AllowScreenContentTools = seq.ScreenContentTools
	if seq.ScreenContentTools == adaptiveBoolean {
		hdr.AllowScreenContentTools = uint8(r.Bit())
	}
	if hdr.AllowScreenContentTools != 0 {
		if seq.ForceIntegerMV == adaptiveBoolean {
			hdr.ForceIntegerMV = uint8(r.Bit())
		} else {
			hdr.ForceIntegerMV = seq.ForceIntegerMV
		}
	}
	if hdr.FrameType.keyOrIntra() {
		hdr.ForceIntegerMV = 1
	}
	if seq.FrameIDNumbersPresent {
		hdr.FrameID = uint32(r.Bits(seq.FrameIDBits))
	}
	if !seq.ReducedStillPicture {
		if hdr.FrameType == FrameSwitch {
			hdr.FrameSizeOverride = true
		} else {
			hdr.FrameSizeOverride = r.Bit() != 0
		}
	}
	if seq.OrderHint {
		hdr.FrameOffset = uint32(r.Bits(seq.OrderHintBits))
	}
	if !hdr.ErrorResilient && hdr.FrameType.interOrSwitch() {
		hdr.PrimaryRefFrame = int(r.Bits(3))
	}
	parseBufferRemovalTime(r, seq, hdr)

	if hdr.FrameType.keyOrIntra() {
		if hdr.FrameType == FrameKey && hdr.ShowFrame {
			hdr.RefreshFrameFlags = 0xff
		} else {
			hdr.RefreshFrameFlags = uint8(r.Bits(8))
		}
		if hdr.RefreshFrameFlags != 0xff && hdr.ErrorResilient && seq.OrderHint {
			r.Skip(8 * seq.OrderHintBits)
		}
		if err := readFrameSize(r, seq, hdr, refs, false); err != nil {
			return nil, err
		}
		if hdr.AllowScreenContentTools != 0 && !hdr.SuperResEnabled {
			hdr.AllowIntraBC = r.Bit() != 0
		}
	} else {
		if hdr.FrameType == FrameSwitch {
			hdr.RefreshFrameFlags = 0xff
		} else {
			hdr.RefreshFrameFlags = uint8(r.Bits(8))
		}
		if hdr.ErrorResilient && seq.OrderHint {
			r.Skip(8 * seq.OrderHintBits)
		}
		if err := parseInterRefs(r, seq, hdr, refs); err != nil {
			return nil, err
		}
		useRef := !hdr.ErrorResilient && hdr.FrameSizeOverride
		if err := readFrameSize(r, seq, hdr, refs, useRef); err != nil {
			return nil, err
		}
		if hdr.ForceIntegerMV == 0 {
			hdr.HP = r.Bit() != 0
		}
		if r.Bit() == 0 {
			_ = r.Bits(2)
		}
		_ = r.Bit() // switchable_motion_mode
		if !hdr.ErrorResilient && seq.RefFrameMVs && seq.OrderHint {
			_ = r.Bit()
		}
	}
	if !seq.ReducedStillPicture && !hdr.DisableCDFUpdate {
		hdr.RefreshContext = r.Bit() == 0
	}
	if err := parseTiling(r, seq, hdr); err != nil {
		return nil, err
	}
	if err := parseHeaderFilters(r, seq, hdr, refs); err != nil {
		return nil, err
	}
	if err := parseHeaderTail(r, seq, hdr, refs); err != nil {
		return nil, err
	}

	if seq.FilmGrainParamsPresent && (hdr.ShowFrame || hdr.ShowableFrame) {
		hdr.GrainSignaled = true
		hdr.GrainBitsStart = r.Position()
		fg, slot, err := parseFilmGrain(r, seq, hdr.FrameType, hdr.RefIdx, refs)
		if err != nil {
			return nil, err
		}
		hdr.GrainBitsEnd = r.Position()
		hdr.FilmGrain = fg
		hdr.GrainRefSlot = slot
		if fg != nil && fg.Apply {
			if slot != nil {
				source := refs[*slot].Index
				hdr.GrainSourceFrame = &source
			} else {
				source := index
				hdr.GrainSourceFrame = &source
			}
		}
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	hdr.HeaderBits = r.Position()
	hdr.HeaderBytes = (r.Position() + 7) / 8
	hdr.OBUPayloadBytes = len(payload)
	if obu.Type == OBUFrame {
		r.Skip((8 - r.Position()%8) % 8)
		hdr.HeaderBytes = r.Position() / 8
		hdr.TileBytes = len(payload) - hdr.HeaderBytes
	} else {
		if err := r.CheckTrailingBits(); err != nil {
			return nil, err
		}
		hdr.TrailingBits = r.Position() - hdr.HeaderBits
		hdr.HeaderBytes = (hdr.HeaderBits + 7) / 8
	}
	return hdr, nil
}

func parseBufferRemovalTime(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader) {
	if !seq.DecoderModelInfoPresent {
		return
	}
	if r.Bit() == 0 {
		return
	}
	for _, op := range seq.OperatingPoints {
		if !op.DecoderModelParam {
			continue
		}
		inTemporal := (op.IDC >> hdr.TemporalID) & 1
		inSpatial := (op.IDC >> (hdr.SpatialID + 8)) & 1
		if op.IDC == 0 || (inTemporal != 0 && inSpatial != 0) {
			r.Skip(seq.BufferRemovalDelayLength)
		}
	}
}

func readFrameSize(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader,
	refs *[8]RefFrame, useRef bool) error {
	if useRef {
		for i := 0; i < 7; i++ {
			if r.Bit() == 0 {
				continue
			}
			ref := refs[hdr.RefIdx[i]]
			if !ref.Valid {
				return fmt.Errorf("frame size references empty slot %d", hdr.RefIdx[i])
			}
			hdr.Width = ref.Width
			hdr.Height = ref.Height
			hdr.RenderWidth = ref.RenderWidth
			hdr.RenderHeight = ref.RenderHeight
			applySuperRes(r, seq, hdr)
			return r.Err()
		}
	}
	if hdr.FrameSizeOverride {
		hdr.Width = int(r.Bits(seq.WidthBits)) + 1
		hdr.Height = int(r.Bits(seq.HeightBits)) + 1
		if hdr.Width > seq.MaxWidth || hdr.Height > seq.MaxHeight {
			return fmt.Errorf("frame size %dx%d exceeds sequence maximum", hdr.Width, hdr.Height)
		}
		hdr.RenderWidth = hdr.Width
		hdr.RenderHeight = hdr.Height
	} else {
		hdr.Width = seq.MaxWidth
		hdr.Height = seq.MaxHeight
		hdr.RenderWidth = hdr.Width
		hdr.RenderHeight = hdr.Height
	}
	applySuperRes(r, seq, hdr)
	if r.Bit() != 0 {
		hdr.RenderWidth = int(r.Bits(16)) + 1
		hdr.RenderHeight = int(r.Bits(16)) + 1
	}
	return r.Err()
}

func applySuperRes(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader) {
	if seq.SuperRes {
		hdr.SuperResEnabled = r.Bit() != 0
	}
	hdr.codedWidth = hdr.Width
	if hdr.SuperResEnabled {
		d := 9 + int(r.Bits(3))
		hdr.codedWidth = max((hdr.Width*8+(d>>1))/d, min(16, hdr.Width))
	}
}

func parseInterRefs(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader,
	refs *[8]RefFrame) error {
	if !seq.OrderHint || r.Bit() == 0 {
		for i := range hdr.RefIdx {
			hdr.RefIdx[i] = uint8(r.Bits(3))
			if seq.FrameIDNumbersPresent {
				_ = r.Bits(seq.DeltaFrameIDBits)
			}
		}
		return r.Err()
	}
	hdr.RefIdx[0] = uint8(r.Bits(3))
	hdr.RefIdx[3] = uint8(r.Bits(3))
	if !refsValid(refs) {
		return fmt.Errorf("frame_ref_short_signaling requires eight valid references")
	}
	var offsets [8]int32
	earliestRef := 0
	earliestOffset := int32(1<<31 - 1)
	for i := range offsets {
		offsets[i] = pocDiff(seq.OrderHintBits, refs[i].FrameOffset, hdr.FrameOffset)
		if offsets[i] < earliestOffset {
			earliestOffset = offsets[i]
			earliestRef = i
		}
	}
	const sentinel = int32(-1 << 31)
	offsets[hdr.RefIdx[0]] = sentinel
	offsets[hdr.RefIdx[3]] = sentinel
	hdr.RefIdx[6] = uint8(latestOffset(offsets, 0))
	offsets[hdr.RefIdx[6]] = -1 << 31
	for i := 4; i < 6; i++ {
		idx := earliestUnsignedOffset(offsets)
		if idx < 0 {
			idx = earliestRef
		}
		hdr.RefIdx[i] = uint8(idx)
		offsets[hdr.RefIdx[i]] = -1 << 31
	}
	for _, i := range []int{1, 2} {
		idx := latestOffsetUnsigned(offsets)
		if idx < 0 {
			idx = earliestRef
		} else {
			offsets[idx] = sentinel
		}
		hdr.RefIdx[i] = uint8(idx)
	}
	if seq.FrameIDNumbersPresent {
		for range 7 {
			_ = r.Bits(seq.DeltaFrameIDBits)
		}
	}
	return r.Err()
}

func refsValid(refs *[8]RefFrame) bool {
	for i := range refs {
		if !refs[i].Valid {
			return false
		}
	}
	return true
}

func latestOffset(offsets [8]int32, initial int32) int {
	best := initial
	idx := -1
	for i, off := range offsets {
		if off >= best {
			best = off
			idx = i
		}
	}
	if idx < 0 {
		return 0
	}
	return idx
}

func latestOffsetUnsigned(offsets [8]int32) int {
	best := ^uint32(uint8(0))
	idx := -1
	for i, off := range offsets {
		if uint32(off) >= best {
			best = uint32(off)
			idx = i
		}
	}
	return idx
}

func earliestUnsignedOffset(offsets [8]int32) int {
	best := uint32(0xff)
	idx := -1
	for i, off := range offsets {
		if uint32(off) < best {
			best = uint32(off)
			idx = i
		}
	}
	return idx
}

func pocDiff(bits int, a, b uint32) int32 {
	if bits == 0 {
		return 0
	}
	mask := uint32(1)<<bits - 1
	diff := int32((b - a) & mask)
	half := int32(1) << (bits - 1)
	if diff >= half {
		diff -= 1 << bits
	}
	return diff
}
