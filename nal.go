package hevcau

import (
	"errors"
	"fmt"
)

// Framing identifies how NAL units are delimited in the input byte stream.
type Framing int

const (
	FramingAuto Framing = iota
	FramingAnnexB
	FramingLength
)

const (
	nalTypeVPS       = 32
	nalTypeSPS       = 33
	nalTypePPS       = 34
	nalTypeAUD       = 35
	nalTypeEOS       = 36
	nalTypeEOB       = 37
	nalTypePrefixSEI = 39
	nalTypeSuffixSEI = 40
)

// NALUnit is one HEVC NAL unit and the order-relevant slice fields decoded
// from it (when the NAL is a slice segment).
type NALUnit struct {
	Index           int
	Offset          int
	Raw             []byte
	Type            uint8
	LayerID         uint8
	TemporalIDPlus1 uint8
	Slice           *SliceHeader
	ParseErr        error
}

func (n *NALUnit) IsVCL() bool {
	return n.Type <= 31
}

func (n *NALUnit) IsIRAP() bool {
	return n.Type >= 16 && n.Type <= 23
}

type rawNAL struct {
	offset int
	data   []byte
}

func splitAnnexB(data []byte) ([]rawNAL, error) {
	start, payload, _, ok := scanStartCode(data, 0)
	if !ok {
		return nil, errors.New("no Annex B start code found")
	}
	for _, b := range data[:start] {
		if b != 0 {
			return nil, fmt.Errorf("unexpected %d bytes before the first Annex B start code", start)
		}
	}

	var out []rawNAL
	for {
		nextStart, nextPayload, _, more := scanStartCode(data, payload)
		end := len(data)
		if more {
			end = nextStart
		}
		if end <= payload {
			return nil, fmt.Errorf("empty NAL unit at byte offset %d", start)
		}
		out = append(out, rawNAL{offset: payload, data: data[payload:end]})
		if !more {
			return out, nil
		}
		start, payload = nextStart, nextPayload
	}
}

// scanStartCode returns the offset of the start-code prefix, the first byte of
// the NAL payload, and the prefix length. A zero byte immediately preceding a
// 00 00 01 sequence is treated as a four-byte start code.
func scanStartCode(data []byte, from int) (start, payload, codeLen int, ok bool) {
	for i := from; i+2 < len(data); i++ {
		if data[i] != 0 || data[i+1] != 0 || data[i+2] != 1 {
			continue
		}
		start, codeLen = i, 3
		if i > from && data[i-1] == 0 {
			start, codeLen = i-1, 4
		}
		return start, i + 3, codeLen, true
	}
	return 0, 0, 0, false
}

func splitLengthPrefixed(data []byte, lengthSize int) ([]rawNAL, error) {
	if lengthSize != 1 && lengthSize != 2 && lengthSize != 3 && lengthSize != 4 {
		return nil, fmt.Errorf("unsupported NAL length size %d", lengthSize)
	}
	var out []rawNAL
	for pos := 0; pos < len(data); {
		if len(data)-pos < lengthSize {
			return nil, fmt.Errorf("truncated NAL length at byte offset %d", pos)
		}
		n := readLength(data[pos:pos+lengthSize], lengthSize)
		pos += lengthSize
		if n == 0 {
			return nil, fmt.Errorf("zero-length NAL unit at byte offset %d", pos-lengthSize)
		}
		if n > uint64(len(data)-pos) {
			return nil, fmt.Errorf("NAL length %d at byte offset %d exceeds remaining data", n, pos-lengthSize)
		}
		out = append(out, rawNAL{offset: pos, data: data[pos : pos+int(n)]})
		pos += int(n)
	}
	return out, nil
}

func readLength(buf []byte, lengthSize int) uint64 {
	var n uint64
	for _, b := range buf[:lengthSize] {
		n = n<<8 | uint64(b)
	}
	return n
}

// splitNALs auto-detects Annex B versus length-prefixed framing (normally the
// four-byte format used by hvcC/MP4). For length-prefixed input the candidate
// length sizes are tried in order and the entire stream must parse cleanly.
func splitNALs(data []byte, framing Framing, lengthSize int) ([]rawNAL, Framing, int, error) {
	switch framing {
	case FramingAnnexB:
		nals, err := splitAnnexB(data)
		return nals, FramingAnnexB, 0, err
	case FramingLength:
		nals, err := splitLengthPrefixed(data, lengthSize)
		return nals, FramingLength, lengthSize, err
	case FramingAuto:
		if _, _, _, ok := scanStartCode(data, 0); ok {
			nals, err := splitAnnexB(data)
			return nals, FramingAnnexB, 0, err
		}
		candidates := []int{lengthSize, 4, 2, 1, 3}
		var lastErr error
		for _, size := range candidates {
			if size == 0 {
				continue
			}
			nals, err := splitLengthPrefixed(data, size)
			if err == nil && len(nals) > 0 {
				return nals, FramingLength, size, nil
			}
			if err != nil {
				lastErr = err
			}
		}
		if lastErr == nil {
			lastErr = errors.New("input is neither Annex B nor a valid length-prefixed NAL stream")
		}
		return nil, FramingAuto, 0, lastErr
	default:
		return nil, framing, 0, fmt.Errorf("unknown framing %d", framing)
	}
}

func parseNALHeader(raw []byte) (typ, layerID, tidPlus1 uint8, err error) {
	if len(raw) < 2 {
		return 0, 0, 0, fmt.Errorf("%w: NAL unit is shorter than its two-byte header", errBitstream)
	}
	if raw[0]&0x80 != 0 {
		return 0, 0, 0, errors.New("forbidden_zero_bit is set")
	}
	typ = (raw[0] >> 1) & 0x3f
	layerID = ((raw[0] & 1) << 5) | (raw[1] >> 3)
	tidPlus1 = raw[1] & 7
	if tidPlus1 == 0 {
		return 0, 0, 0, errors.New("nuh_temporal_id_plus1 is zero")
	}
	return typ, layerID, tidPlus1, nil
}

// rbspFromEBSP removes emulation_prevention_three_byte bytes from a NAL
// payload (the bytes following the two-byte NAL header).
func rbspFromEBSP(data []byte) []byte {
	out := make([]byte, 0, len(data))
	zeroCount := 0
	for _, b := range data {
		if zeroCount >= 2 && b == 0x03 {
			zeroCount = 0
			continue
		}
		out = append(out, b)
		if b == 0 {
			zeroCount++
		} else {
			zeroCount = 0
		}
	}
	return out
}

func writeLengthPrefixedLength(buf []byte, n int, lengthSize int) {
	var value uint64
	switch lengthSize {
	case 1:
		value = uint64(uint8(n))
	case 2:
		value = uint64(uint16(n))
	case 3:
		value = uint64(uint32(n))
	case 4:
		value = uint64(uint32(n))
	}
	for i := lengthSize - 1; i >= 0; i-- {
		buf[i] = byte(value)
		value >>= 8
	}
}
