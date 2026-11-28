package av1prefix

import (
	"fmt"
	"sort"
)

// OBUType is the four-bit AV1 Open Bitstream Unit type.
type OBUType uint8

const (
	OBUReserved          OBUType = 0
	OBUSequenceHeader    OBUType = 1
	OBUTemporalDelimiter OBUType = 2
	OBUFrameHeader       OBUType = 3
	OBUTileGroup         OBUType = 4
	OBUMetadata          OBUType = 5
	OBUFrame             OBUType = 6
	OBURedundantFrameHdr OBUType = 7
	OBUTileList          OBUType = 8
	OBUPadding           OBUType = 15
)

func (t OBUType) String() string {
	switch t {
	case OBUSequenceHeader:
		return "sequence_header"
	case OBUTemporalDelimiter:
		return "temporal_delimiter"
	case OBUFrameHeader:
		return "frame_header"
	case OBUTileGroup:
		return "tile_group"
	case OBUMetadata:
		return "metadata"
	case OBUFrame:
		return "frame"
	case OBURedundantFrameHdr:
		return "redundant_frame_header"
	case OBUTileList:
		return "tile_list"
	case OBUPadding:
		return "padding"
	default:
		return fmt.Sprintf("reserved_%d", uint8(t))
	}
}

// OBU is a byte-exact record of one OBU found in the assembled stream.
type OBU struct {
	ID            string
	Index         int
	Type          OBUType
	Offset        int
	Size          int
	HeaderSize    int
	PayloadOffset int
	PayloadSize   int
	TemporalID    uint8
	SpatialID     uint8
	StartSlice    int
	EndSlice      int
	Complete      bool
	Truncated     bool
	Error         string
}

type obuSpan struct {
	OBU
	payload []byte
	declEnd int
}

type scanProblem struct {
	offset  int
	message string
}

type scanOptions struct {
	boundaries []int
}

func scanOBUs(data []byte, opts scanOptions) ([]*obuSpan, []scanProblem) {
	boundaries := normalizeBoundaries(opts.boundaries, len(data))
	var spans []*obuSpan
	var problems []scanProblem

	for pos := 0; pos < len(data); {
		start := pos
		headerStart := pos
		header, ok := parseOBUHeader(data, &pos)
		if !ok {
			next := findNextOBU(data, pos+1)
			if next < 0 {
				problems = append(problems, scanProblem{offset: start, message: "invalid OBU header before end of stream"})
				break
			}
			problems = append(problems, scanProblem{offset: start, message: "invalid OBU header; resynchronized at next OBU"})
			pos = next
			continue
		}

		span := &obuSpan{OBU: OBU{
			Index:         len(spans),
			ID:            fmt.Sprintf("obu-%d", len(spans)),
			Type:          header.typ,
			Offset:        start,
			HeaderSize:    pos - headerStart,
			PayloadOffset: pos,
			TemporalID:    header.temporalID,
			SpatialID:     header.spatialID,
			StartSlice:    sliceAt(boundaries, start),
			Complete:      true,
		}}

		if !header.hasSize {
			span.EndSlice = len(boundaries) - 2
			span.PayloadSize = len(data) - pos
			span.Size = len(data) - start
			span.Complete = false
			span.Truncated = true
			span.Error = "OBU has no size field; its boundary is ambiguous"
			problems = append(problems, scanProblem{offset: start, message: span.Error})
			spans = append(spans, span)
			break
		}

		size, sizeBytes, ok := readLEB128(data[pos:])
		if !ok {
			span.Complete = false
			span.Truncated = true
			span.Error = "truncated OBU size field"
			span.Size = len(data) - start
			span.PayloadSize = len(data) - pos
			span.EndSlice = len(boundaries) - 2
			problems = append(problems, scanProblem{offset: start, message: span.Error})
			spans = append(spans, span)
			break
		}
		span.HeaderSize += sizeBytes
		span.PayloadOffset = pos + sizeBytes
		span.PayloadSize = size
		span.declEnd = span.PayloadOffset + size

		end := span.declEnd
		if end > len(data) {
			end = len(data)
			span.Complete = false
			span.Truncated = true
			span.Error = fmt.Sprintf("OBU declares %d payload bytes but only %d remain", size, len(data)-span.PayloadOffset)
			problems = append(problems, scanProblem{offset: start, message: span.Error})
		}

		// A network slice can cut a metadata OBU and the next slice can start
		// with a fresh OBU. Recover at that boundary instead of swallowing the
		// following frame dependencies as metadata payload.
		if span.Type == OBUMetadata || end > len(data) {
			for _, boundary := range boundaries {
				if boundary <= span.PayloadOffset || boundary >= span.declEnd || boundary >= len(data) {
					continue
				}
				if !plausibleOBUAt(data, boundary) {
					continue
				}
				end = boundary
				span.Complete = false
				span.Truncated = true
				span.Error = fmt.Sprintf("OBU truncated at network boundary %d", boundary)
				problems = append(problems, scanProblem{offset: start, message: span.Error})
				break
			}
		}

		if end < span.PayloadOffset {
			end = span.PayloadOffset
		}
		span.payload = data[span.PayloadOffset:minInt(end, len(data))]
		span.PayloadSize = len(span.payload)
		span.Size = end - start
		span.EndSlice = maxInt(span.StartSlice, sliceAt(boundaries, maxInt(start, end-1)))
		spans = append(spans, span)

		if end <= pos {
			problems = append(problems, scanProblem{offset: start, message: "OBU parser made no progress"})
			break
		}
		pos = end
	}
	return spans, problems
}

type parsedOBUHeader struct {
	typ        OBUType
	hasSize    bool
	temporalID uint8
	spatialID  uint8
}

func parseOBUHeader(data []byte, pos *int) (parsedOBUHeader, bool) {
	if *pos >= len(data) {
		return parsedOBUHeader{}, false
	}
	b := data[*pos]
	*pos++
	if b&0x80 != 0 || b&0x01 != 0 {
		return parsedOBUHeader{}, false
	}
	typ := OBUType((b >> 3) & 0x0f)
	if !validOBUType(typ) {
		return parsedOBUHeader{}, false
	}
	h := parsedOBUHeader{typ: typ, hasSize: b&0x02 != 0}
	if b&0x04 != 0 {
		if *pos >= len(data) {
			return parsedOBUHeader{}, false
		}
		ext := data[*pos]
		*pos++
		h.temporalID = (ext >> 5) & 0x07
		h.spatialID = (ext >> 3) & 0x03
		if ext&0x07 != 0 {
			return parsedOBUHeader{}, false
		}
	}
	return h, true
}

func validOBUType(t OBUType) bool {
	return t >= OBUSequenceHeader && t <= OBUTileList || t == OBUPadding
}

func readLEB128(data []byte) (int, int, bool) {
	var value uint64
	for i := 0; i < 8 && i < len(data); i++ {
		b := data[i]
		value |= uint64(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			if value > uint64(^uint(0)>>1) {
				return 0, 0, false
			}
			return int(value), i + 1, true
		}
	}
	return 0, 0, false
}

func plausibleOBUAt(data []byte, offset int) bool {
	pos := offset
	h, ok := parseOBUHeader(data, &pos)
	if !ok || !h.hasSize {
		return false
	}
	size, sizeBytes, ok := readLEB128(data[pos:])
	if !ok {
		return false
	}
	return pos+sizeBytes+size <= len(data)
}

func findNextOBU(data []byte, from int) int {
	for pos := maxInt(0, from); pos < len(data); pos++ {
		if plausibleOBUAt(data, pos) {
			return pos
		}
	}
	return -1
}

func normalizeBoundaries(boundaries []int, length int) []int {
	out := []int{0}
	for _, b := range boundaries {
		if b <= 0 || b >= length || b <= out[len(out)-1] {
			continue
		}
		out = append(out, b)
	}
	if out[len(out)-1] != length {
		out = append(out, length)
	}
	return out
}

func sliceAt(boundaries []int, offset int) int {
	if len(boundaries) < 2 {
		return 0
	}
	i := sort.Search(len(boundaries), func(i int) bool { return boundaries[i] > offset })
	if i == 0 {
		return 0
	}
	return minInt(i-1, len(boundaries)-2)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
