package av1

import "fmt"

type bitReader struct {
	data []byte
	bit  int
	err  error
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("bit %d: %s", r.bit, fmt.Sprintf(format, args...))
	}
}

func (r *bitReader) bits(n int) uint32 {
	if n < 0 || n > 32 {
		r.fail("invalid bit count %d", n)
		return 0
	}
	if r.err != nil {
		return 0
	}
	if r.bit+n > len(r.data)*8 {
		r.fail("unexpected end of data")
		return 0
	}
	var v uint32
	for n > 0 {
		byteIndex := r.bit >> 3
		offset := r.bit & 7
		avail := 8 - offset
		take := n
		if take > avail {
			take = avail
		}
		shift := avail - take
		mask := uint32((1 << take) - 1)
		v = (v << take) | (uint32(r.data[byteIndex]>>shift) & mask)
		r.bit += take
		n -= take
	}
	return v
}

func (r *bitReader) flag() bool {
	return r.bits(1) != 0
}

func (r *bitReader) uv() uint32 {
	leadingZeros := 0
	for {
		if r.err != nil {
			return 0
		}
		b := r.bits(1)
		if b != 0 {
			break
		}
		leadingZeros++
		if leadingZeros > 31 {
			r.fail("UVLC code is too long")
			return 0
		}
	}
	if leadingZeros == 0 {
		return 0
	}
	return (uint32(1) << leadingZeros) - 1 + r.bits(leadingZeros)
}

func (r *bitReader) done() error {
	return r.err
}
