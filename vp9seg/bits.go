package vp9seg

import "errors"

// ErrUnexpectedEOF is returned when a read goes past the end of the buffer.
var ErrUnexpectedEOF = errors.New("vp9seg: unexpected end of buffer")

// bitReader reads literal values from the VP9 uncompressed frame header.
// Bits are consumed most-significant-bit first within each byte, matching
// the f(n)/L(n) notation of the VP9 bitstream specification.
type bitReader struct {
	data []byte
	pos  int // byte position
	bit  uint8
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

// Bit reads a single bit.
func (r *bitReader) Bit() (int, error) {
	if r.pos >= len(r.data) {
		return 0, ErrUnexpectedEOF
	}
	v := int(r.data[r.pos]>>(7-r.bit)) & 1
	r.bit++
	if r.bit == 8 {
		r.bit = 0
		r.pos++
	}
	return v, nil
}

// Bits reads n bits (0 <= n <= 32) as an unsigned integer, MSB first.
func (r *bitReader) Bits(n int) (uint32, error) {
	if n < 0 || n > 32 {
		return 0, errors.New("vp9seg: invalid bit count")
	}
	var v uint32
	for i := 0; i < n; i++ {
		b, err := r.Bit()
		if err != nil {
			return 0, err
		}
		v = v<<1 | uint32(b)
	}
	return v, nil
}

// SignedBits reads a signed literal: n magnitude bits followed by a sign bit.
func (r *bitReader) SignedBits(n int) (int, error) {
	mag, err := r.Bits(n)
	if err != nil {
		return 0, err
	}
	sign, err := r.Bit()
	if err != nil {
		return 0, err
	}
	if sign != 0 {
		return -int(mag), nil
	}
	return int(mag), nil
}

// ByteOffset returns the number of whole bytes consumed so far, rounding up
// when the reader is positioned mid-byte.
func (r *bitReader) ByteOffset() int {
	if r.bit != 0 {
		return r.pos + 1
	}
	return r.pos
}
