package av1prefix

import (
	"fmt"
	"math/bits"
)

type bitReader struct {
	data []byte
	pos  int
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) read(n int) (uint64, error) {
	if n < 0 || n > 64 {
		return 0, fmt.Errorf("invalid bit count %d", n)
	}
	if n == 0 {
		return 0, nil
	}
	if r.pos+n > len(r.data)*8 {
		return 0, fmt.Errorf("truncated bitstream at bit %d: need %d bits", r.pos, n)
	}

	var value uint64
	for n > 0 {
		byteIndex := r.pos >> 3
		bitIndex := r.pos & 7
		available := 8 - bitIndex
		take := n
		if take > available {
			take = available
		}
		shift := available - take
		mask := byte((1 << take) - 1)
		value = (value << take) | uint64((r.data[byteIndex]>>shift)&mask)
		r.pos += take
		n -= take
	}
	return value, nil
}

func (r *bitReader) bit() (uint8, error) {
	value, err := r.read(1)
	return uint8(value), err
}

func (r *bitReader) skip(n int) error {
	_, err := r.read(n)
	return err
}

func (r *bitReader) alignByte() {
	if rem := r.pos & 7; rem != 0 {
		r.pos += 8 - rem
	}
}

func (r *bitReader) bytesRead() int {
	return (r.pos + 7) >> 3
}

func (r *bitReader) uvlc() (uint64, error) {
	leadingZeros := 0
	for {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		if b == 1 {
			break
		}
		leadingZeros++
		if leadingZeros > 32 {
			return 0, fmt.Errorf("uvlc value exceeds 32 leading zero bits")
		}
	}
	if leadingZeros == 0 {
		return 0, nil
	}
	rest, err := r.read(leadingZeros)
	if err != nil {
		return 0, err
	}
	return (uint64(1) << leadingZeros) - 1 + rest, nil
}

func (r *bitReader) ns(n int) (int, error) {
	if n <= 0 {
		return 0, fmt.Errorf("invalid ns alphabet size %d", n)
	}
	if n == 1 {
		return 0, nil
	}
	w := bits.Len(uint(n - 1))
	m := (1 << w) - n
	v, err := r.read(w - 1)
	if err != nil {
		return 0, err
	}
	if int(v) < m {
		return int(v), nil
	}
	extra, err := r.bit()
	if err != nil {
		return 0, err
	}
	return (int(v) << 1) - m + int(extra), nil
}
