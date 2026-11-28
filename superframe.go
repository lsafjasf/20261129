// Package vp9superframe parses and repairs VP9 superframe payloads without
// consuming bytes from an adjacent packet.
package vp9superframe

import (
	"errors"
	"fmt"
)

const (
	// MaxFrames is the maximum number of frames encoded by a VP9 superframe
	// index.
	MaxFrames = 8

	markerMask  = 0xe0
	markerBits  = 0xc0
	indexFixed  = 2
	maxSizeLen  = 4
	frameMask   = 0xc0
	frameMarker = 0x80
)

var (
	// ErrNoSuperframeIndex means the payload does not end with a superframe
	// index. A plain single VP9 frame is not a superframe.
	ErrNoSuperframeIndex = errors.New("vp9: no superframe index")
	// ErrInvalidSuperframeIndex means the trailing marker, leading marker, or
	// encoded index layout is inconsistent.
	ErrInvalidSuperframeIndex = errors.New("vp9: invalid superframe index")
	// ErrTruncated means the index declares more frame bytes than are present
	// before the index. Parse still returns every complete frame it found.
	ErrTruncated = errors.New("vp9: truncated superframe")
	// ErrUnexpectedPayload means frame data was left between the last declared
	// frame and the index.
	ErrUnexpectedPayload = errors.New("vp9: payload exceeds declared frame sizes")
	// ErrInvalidFrameHeader means a complete subframe does not start with a VP9
	// uncompressed frame header.
	ErrInvalidFrameHeader = errors.New("vp9: invalid frame header")
	// ErrNoCompleteFrames means there is nothing safe to re-package.
	ErrNoCompleteFrames = errors.New("vp9: no complete frames")
)

// Index describes the VP9 superframe index at the end of a payload.
type Index struct {
	Marker     byte
	Frames     int
	SizeBytes  int
	Offset     int
	End        int
	FrameSizes []uint32
}

// FrameHeader contains the fields of the VP9 uncompressed frame header that
// determine whether the frame is displayed.
type FrameHeader struct {
	Profile           int
	ShowExistingFrame bool
	KeyFrame          bool
	ShowFrame         bool
	ErrorResilient    bool
	Visible           bool
}

// Frame is one complete subframe. Data aliases the packet passed to Parse and
// is never modified.
type Frame struct {
	Offset int
	Size   int
	Header FrameHeader
	Data   []byte
}

// Truncation identifies the first frame that cannot be completed using bytes
// from this packet only.
type Truncation struct {
	FrameIndex int
	Offset     int
	Declared   uint64
	Available  uint64
	Missing    uint64
}

// Superframe is the result of parsing one complete packet payload.
type Superframe struct {
	Index         Index
	Frames        []Frame
	PayloadEnd    int
	DeclaredBytes uint64
	ConsumedBytes uint64
	SurplusBytes  int
	SurplusOffset int
	Truncated     bool
	Truncation    Truncation
}

// Parse reads the superframe index at the end of data and splits only the
// frame bytes belonging to that index. If the index declares more data than
// the packet contains, Parse returns the complete frames before the cut plus
// an error matching ErrTruncated. It never consumes or invents bytes from a
// following packet.
func Parse(data []byte) (Superframe, error) {
	var parsed Superframe
	if len(data) == 0 {
		return parsed, fmt.Errorf("%w: empty payload", ErrNoSuperframeIndex)
	}

	marker := data[len(data)-1]
	if marker&markerMask != markerBits {
		return parsed, fmt.Errorf("%w: trailing byte %#x", ErrNoSuperframeIndex, marker)
	}

	frames := int(marker&0x07) + 1
	sizeBytes := int((marker>>3)&0x03) + 1
	indexSize := indexFixed + frames*sizeBytes
	if len(data) < indexSize {
		return parsed, fmt.Errorf("%w: need %d index bytes, have %d",
			ErrInvalidSuperframeIndex, indexSize, len(data))
	}

	indexOffset := len(data) - indexSize
	if data[indexOffset] != marker {
		return parsed, fmt.Errorf("%w: leading marker %#x, trailing marker %#x",
			ErrInvalidSuperframeIndex, data[indexOffset], marker)
	}

	parsed.Index = Index{
		Marker:    marker,
		Frames:    frames,
		SizeBytes: sizeBytes,
		Offset:    indexOffset,
		End:       len(data),
	}
	parsed.Index.FrameSizes = make([]uint32, frames)
	for frameIndex := 0; frameIndex < frames; frameIndex++ {
		sizeOffset := indexOffset + 1 + frameIndex*sizeBytes
		var size uint32
		for byteIndex := 0; byteIndex < sizeBytes; byteIndex++ {
			size |= uint32(data[sizeOffset+byteIndex]) << (8 * byteIndex)
		}
		parsed.Index.FrameSizes[frameIndex] = size
		parsed.DeclaredBytes += uint64(size)
		if size == 0 {
			return parsed, fmt.Errorf("%w: frame %d has zero length",
				ErrInvalidSuperframeIndex, frameIndex)
		}
	}

	parsed.PayloadEnd = indexOffset
	cursor := 0
	for frameIndex, size := range parsed.Index.FrameSizes {
		remaining := uint64(indexOffset - cursor)
		if uint64(size) > remaining {
			parsed.Truncated = true
			parsed.Truncation = Truncation{
				FrameIndex: frameIndex,
				Offset:     cursor,
				Declared:   uint64(size),
				Available:  remaining,
				Missing:    uint64(size) - remaining,
			}
			return parsed, fmt.Errorf("%w: frame %d at offset %d declares %d bytes, only %d available",
				ErrTruncated, frameIndex, cursor, size, remaining)
		}

		end := cursor + int(size)
		header, err := ParseFrameHeader(data[cursor:end])
		if err != nil {
			return parsed, fmt.Errorf("frame %d at offset %d: %w", frameIndex, cursor, err)
		}
		parsed.Frames = append(parsed.Frames, Frame{
			Offset: cursor,
			Size:   int(size),
			Header: header,
			Data:   data[cursor:end],
		})
		cursor = end
		parsed.ConsumedBytes += uint64(size)
	}

	if cursor != indexOffset {
		parsed.SurplusOffset = cursor
		parsed.SurplusBytes = indexOffset - cursor
		return parsed, fmt.Errorf("%w: %d bytes after frame %d",
			ErrUnexpectedPayload, parsed.SurplusBytes, len(parsed.Frames)-1)
	}
	return parsed, nil
}

// Split is a convenience wrapper around Parse that returns the complete
// subframes. On ErrTruncated, frames contains the ones before the cut.
func Split(data []byte) ([]Frame, error) {
	parsed, err := Parse(data)
	return parsed.Frames, err
}

// LastFrame returns the last complete subframe, if any.
func (superframe Superframe) LastFrame() (Frame, bool) {
	if len(superframe.Frames) == 0 {
		return Frame{}, false
	}
	return superframe.Frames[len(superframe.Frames)-1], true
}

// LastVisibleFrame returns the final complete subframe whose own VP9 header
// requests display. It is useful when a later, visible subframe was cut off:
// the returned frame still carries its original show semantics.
func (superframe Superframe) LastVisibleFrame() (Frame, bool) {
	for frameIndex := len(superframe.Frames) - 1; frameIndex >= 0; frameIndex-- {
		if superframe.Frames[frameIndex].Header.Visible {
			return superframe.Frames[frameIndex], true
		}
	}
	return Frame{}, false
}

// ParseFrameHeader decodes the first uncompressed-header byte of a VP9 frame.
// The bit order is marker(2), profile_low, profile_high,
// show_existing_frame, frame_type, show_frame, error_resilient.
func ParseFrameHeader(frame []byte) (FrameHeader, error) {
	if len(frame) == 0 {
		return FrameHeader{}, fmt.Errorf("%w: empty frame", ErrInvalidFrameHeader)
	}
	firstByte := frame[0]
	if firstByte&frameMask != frameMarker {
		return FrameHeader{}, fmt.Errorf("%w: frame marker %#x",
			ErrInvalidFrameHeader, firstByte&frameMask)
	}

	header := FrameHeader{
		Profile:           int((firstByte>>5)&1) + 2*int((firstByte>>4)&1),
		ShowExistingFrame: firstByte&0x08 != 0,
	}
	if header.ShowExistingFrame {
		header.Visible = true
		return header, nil
	}

	header.KeyFrame = firstByte&0x04 == 0
	header.ShowFrame = firstByte&0x02 != 0
	header.ErrorResilient = firstByte&0x01 != 0
	header.Visible = header.ShowFrame
	return header, nil
}
