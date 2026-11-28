package scte35

import "fmt"

type bitReader struct {
	data []byte
	pos  int
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) bitsLeft() int {
	return len(r.data)*8 - r.pos
}

func (r *bitReader) readBits(n int) (uint64, error) {
	if n < 0 || n > 64 {
		return 0, fmt.Errorf("invalid bit count %d", n)
	}
	if r.bitsLeft() < n {
		return 0, fmt.Errorf("unexpected end of section at bit %d (need %d bits)", r.pos, n)
	}

	var value uint64
	for range n {
		byteIndex := r.pos / 8
		bitIndex := 7 - (r.pos % 8)
		value = value<<1 | uint64((r.data[byteIndex]>>bitIndex)&1)
		r.pos++
	}
	return value, nil
}

func (r *bitReader) readByte() (byte, error) {
	value, err := r.readBits(8)
	return byte(value), err
}

func (r *bitReader) skip(n int) error {
	if r.bitsLeft() < n {
		return fmt.Errorf("unexpected end of section at bit %d (skip %d bits)", r.pos, n)
	}
	r.pos += n
	return nil
}

func (r *bitReader) aligned() bool {
	return r.pos%8 == 0
}

func (r *bitReader) byteOffset() int {
	if !r.aligned() {
		return -1
	}
	return r.pos / 8
}

func (r *bitReader) readBytes(n int) ([]byte, error) {
	if !r.aligned() {
		return nil, fmt.Errorf("byte read at unaligned bit %d", r.pos)
	}
	if n < 0 || r.bitsLeft() < n*8 {
		return nil, fmt.Errorf("unexpected end of section at bit %d (need %d bytes)", r.pos, n)
	}
	start := r.pos / 8
	r.pos += n * 8
	return r.data[start : start+n], nil
}
