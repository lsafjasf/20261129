package psipmap

import "fmt"

type bitReader struct {
	data []byte
	pos  int // bit position from the start of data
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) bitsLeft() int {
	return len(r.data)*8 - r.pos
}

func (r *bitReader) read(n int) (uint64, error) {
	if n < 0 || n > 64 || r.bitsLeft() < n {
		return 0, fmt.Errorf("bit reader: need %d bits, have %d", n, r.bitsLeft())
	}
	var value uint64
	for i := 0; i < n; i++ {
		byteIndex := r.pos / 8
		bitIndex := 7 - r.pos%8
		value = value<<1 | uint64((r.data[byteIndex]>>bitIndex)&1)
		r.pos++
	}
	return value, nil
}

func (r *bitReader) skip(n int) error {
	if n < 0 || r.bitsLeft() < n {
		return fmt.Errorf("bit reader: cannot skip %d bits, have %d", n, r.bitsLeft())
	}
	r.pos += n
	return nil
}

func (r *bitReader) readBytes(n int) ([]byte, error) {
	if n < 0 || r.bitsLeft() < n*8 {
		return nil, fmt.Errorf("bit reader: need %d bytes, have %d bits", n, r.bitsLeft())
	}
	if r.pos%8 != 0 {
		return nil, fmt.Errorf("bit reader: byte read at unaligned position %d", r.pos)
	}
	start := r.pos / 8
	r.pos += n * 8
	return r.data[start : start+n], nil
}
