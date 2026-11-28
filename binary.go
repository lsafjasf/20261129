package bdav

import (
	"encoding/binary"
	"fmt"
)

type bitReader struct {
	data []byte
	pos  int
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) remaining() int {
	return len(r.data)*8 - r.pos
}

func (r *bitReader) skip(n int) error {
	if n < 0 || r.remaining() < n {
		return fmt.Errorf("bdav: bit stream truncated at bit %d (need %d, have %d)", r.pos, n, r.remaining())
	}
	r.pos += n
	return nil
}

func (r *bitReader) read(n int) (uint64, error) {
	if n < 0 || n > 64 {
		return 0, fmt.Errorf("bdav: invalid bit count %d", n)
	}
	if r.remaining() < n {
		return 0, fmt.Errorf("bdav: bit stream truncated at bit %d (need %d, have %d)", r.pos, n, r.remaining())
	}
	var v uint64
	for n > 0 {
		idx := r.pos / 8
		off := r.pos % 8
		avail := 8 - off
		take := n
		if take > avail {
			take = avail
		}
		shift := avail - take
		mask := byte((1 << take) - 1)
		v = (v << take) | uint64((r.data[idx]>>shift)&mask)
		r.pos += take
		n -= take
	}
	return v, nil
}

func (r *bitReader) bytePos() int {
	return r.pos / 8
}

func (r *bitReader) seekByte(pos int) error {
	if pos < 0 || pos > len(r.data) {
		return fmt.Errorf("bdav: seek to byte %d outside %d-byte buffer", pos, len(r.data))
	}
	r.pos = pos * 8
	return nil
}

func (r *bitReader) readBE32() (uint32, error) {
	v, err := r.read(32)
	return uint32(v), err
}

func (r *bitReader) readBE16() (uint16, error) {
	v, err := r.read(16)
	return uint16(v), err
}

func u16(data []byte, off int) (uint16, bool) {
	if off < 0 || off+2 > len(data) {
		return 0, false
	}
	return binary.BigEndian.Uint16(data[off : off+2]), true
}

func u32(data []byte, off int) (uint32, bool) {
	if off < 0 || off+4 > len(data) {
		return 0, false
	}
	return binary.BigEndian.Uint32(data[off : off+4]), true
}

func boundedSection(data []byte, start, minLen int) ([]byte, error) {
	if start < 0 || start+4 > len(data) {
		return nil, fmt.Errorf("bdav: section offset %d outside %d-byte file", start, len(data))
	}
	n := int(binary.BigEndian.Uint32(data[start : start+4]))
	if n < minLen {
		return nil, fmt.Errorf("bdav: section at %d has invalid length %d (minimum %d)", start, n, minLen)
	}
	if start+4+n > len(data) {
		return nil, fmt.Errorf("bdav: section at %d overruns file (length %d, available %d)", start, n, len(data)-start-4)
	}
	return data[start+4 : start+4+n], nil
}

func ascii(data []byte, off, n int) string {
	if off < 0 || off+n > len(data) {
		return ""
	}
	b := data[off : off+n]
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return string(b)
		}
	}
	return string(b)
}
