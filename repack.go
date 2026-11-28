package vp9superframe

import (
	"fmt"
	"math"
)

// Repack builds a valid payload from the complete frames retained by Parse.
// It rewrites only the superframe index; the bytes and show flags of every
// retained frame are copied unchanged. One frame is emitted without an index
// because a one-frame superframe index is unnecessary.
func Repack(superframe Superframe) ([]byte, error) {
	if len(superframe.Frames) == 0 {
		return nil, ErrNoCompleteFrames
	}

	frames := make([][]byte, len(superframe.Frames))
	for frameIndex := range superframe.Frames {
		frames[frameIndex] = superframe.Frames[frameIndex].Data
	}
	return Encode(frames)
}

// Encode joins frames and appends a VP9 superframe index. Frame bytes are
// preserved verbatim, including show_frame and show_existing_frame bits.
func Encode(frames [][]byte) ([]byte, error) {
	if len(frames) == 0 {
		return nil, ErrNoCompleteFrames
	}
	if len(frames) > MaxFrames {
		return nil, fmt.Errorf("%w: %d frames", ErrInvalidSuperframeIndex, len(frames))
	}

	var total, maxFrame uint64
	for frameIndex, frame := range frames {
		if len(frame) == 0 {
			return nil, fmt.Errorf("%w: frame %d has zero length",
				ErrInvalidSuperframeIndex, frameIndex)
		}
		if _, err := ParseFrameHeader(frame); err != nil {
			return nil, fmt.Errorf("frame %d: %w", frameIndex, err)
		}
		total += uint64(len(frame))
		if uint64(len(frame)) > maxFrame {
			maxFrame = uint64(len(frame))
		}
	}

	if len(frames) == 1 {
		if total > uint64(math.MaxInt) {
			return nil, fmt.Errorf("%w: payload too large", ErrInvalidSuperframeIndex)
		}
		return append([]byte(nil), frames[0]...), nil
	}

	sizeBytes := 1
	for sizeBytes < maxSizeLen && maxFrame > uint64(maxUint(sizeBytes)) {
		sizeBytes++
	}
	if maxFrame > maxUint(maxSizeLen) {
		return nil, fmt.Errorf("%w: frame too large for index", ErrInvalidSuperframeIndex)
	}
	indexSize := indexFixed + len(frames)*sizeBytes
	if total > uint64(math.MaxInt-indexSize) {
		return nil, fmt.Errorf("%w: payload too large", ErrInvalidSuperframeIndex)
	}

	marker := byte(markerBits | ((sizeBytes - 1) << 3) | (len(frames) - 1))
	out := make([]byte, 0, int(total)+indexSize)
	for _, frame := range frames {
		out = append(out, frame...)
	}

	out = append(out, marker)
	for _, frame := range frames {
		size := uint64(len(frame))
		for byteIndex := 0; byteIndex < sizeBytes; byteIndex++ {
			out = append(out, byte(size>>(8*byteIndex)))
		}
	}
	out = append(out, marker)
	return out, nil
}

func maxUint(sizeBytes int) uint64 {
	return uint64(1)<<(8*sizeBytes) - 1
}
