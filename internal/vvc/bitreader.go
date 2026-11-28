package vvc

import (
	"errors"
	"fmt"
)

var errUnexpectedEOF = errors.New("unexpected end of RBSP")

type bitReader struct {
	data []byte
	pos  int
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) bits(n uint) (uint32, error) {
	if n > 32 {
		return 0, fmt.Errorf("read %d bits: %w", n, errUnexpectedEOF)
	}
	if r.pos+int(n) > len(r.data)*8 {
		return 0, errUnexpectedEOF
	}
	var v uint32
	for i := uint(0); i < n; i++ {
		byteIndex := (r.pos + int(i)) / 8
		bitIndex := 7 - uint((r.pos+int(i))%8)
		v = (v << 1) | uint32((r.data[byteIndex]>>bitIndex)&1)
	}
	r.pos += int(n)
	return v, nil
}

func (r *bitReader) flag() (bool, error) {
	v, err := r.bits(1)
	return v != 0, err
}

func (r *bitReader) ue() (uint32, error) {
	zeros := 0
	for {
		b, err := r.flag()
		if err != nil {
			return 0, err
		}
		if b {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, errors.New("Exp-Golomb code exceeds 31 prefix bits")
		}
	}
	if zeros == 0 {
		return 0, nil
	}
	rest, err := r.bits(uint(zeros))
	if err != nil {
		return 0, err
	}
	return (1 << zeros) - 1 + rest, nil
}

func (r *bitReader) se() (int32, error) {
	v, err := r.ue()
	if err != nil {
		return 0, err
	}
	if v&1 == 1 {
		return int32((v + 1) / 2), nil
	}
	return -int32(v / 2), nil
}

func (r *bitReader) align() error {
	rem := r.pos % 8
	if rem == 0 {
		return nil
	}
	_, err := r.bits(uint(8 - rem))
	return err
}

func (r *bitReader) byteAligned() bool {
	return r.pos%8 == 0
}

func (r *bitReader) skip(n int) error {
	if n < 0 || r.pos+n > len(r.data)*8 {
		return errUnexpectedEOF
	}
	r.pos += n
	return nil
}

func ceilLog2(v int) uint {
	if v <= 1 {
		return 0
	}
	n := uint(0)
	for x := v - 1; x > 0; x >>= 1 {
		n++
	}
	return n
}
