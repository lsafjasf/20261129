package hevcau

import "fmt"

// BytesAfter serializes the rebuilt NAL order using the same framing as the
// input. Reordered slice payloads themselves are preserved byte-for-byte.
func (s *Stream) BytesAfter() ([]byte, error) {
	nals := s.OrderedNALs()
	if s.Framing == FramingAnnexB {
		out := make([]byte, 0, len(s.Data))
		for _, n := range nals {
			out = append(out, 0, 0, 0, 1)
			out = append(out, n.Raw...)
		}
		return out, nil
	}

	lengthSize := s.LengthSize
	if lengthSize == 0 {
		lengthSize = 4
	}
	for _, n := range nals {
		if len(n.Raw) >= 1<<(8*lengthSize) {
			return nil, fmt.Errorf("NAL unit #%d is too large for a %d-byte length field", n.Index, lengthSize)
		}
	}
	prefixLen := 0
	for _, n := range nals {
		prefixLen += lengthSize + len(n.Raw)
	}
	out := make([]byte, 0, prefixLen)
	var lengthBuf [4]byte
	for _, n := range nals {
		writeLengthPrefixedLength(lengthBuf[:lengthSize], len(n.Raw), lengthSize)
		out = append(out, lengthBuf[:lengthSize]...)
		out = append(out, n.Raw...)
	}
	return out, nil
}
