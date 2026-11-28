package hevcau

import (
	"errors"
	"fmt"
)

var errBitstream = errors.New("truncated or invalid HEVC bitstream")

// bitReader reads the RBSP syntax of an HEVC NAL unit.
type bitReader struct {
	data []byte
	pos  int
	err  error
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{data: data}
}

func (r *bitReader) remaining() int {
	return len(r.data)*8 - r.pos
}

func (r *bitReader) u(n int) uint64 {
	if n < 0 || n > 64 {
		r.fail(fmt.Errorf("%w: invalid fixed-width read of %d bits", errBitstream, n))
		return 0
	}
	if n == 0 {
		return 0
	}
	if r.err != nil {
		return 0
	}
	if r.remaining() < n {
		r.fail(fmt.Errorf("%w: need %d bits, have %d", errBitstream, n, r.remaining()))
		return 0
	}

	var value uint64
	for i := 0; i < n; i++ {
		bytePos := r.pos >> 3
		bitPos := 7 - uint(r.pos&7)
		value = value<<1 | uint64((r.data[bytePos]>>bitPos)&1)
		r.pos++
	}
	return value
}

func (r *bitReader) flag() bool {
	return r.u(1) == 1
}

func (r *bitReader) ue() uint32 {
	if r.err != nil {
		return 0
	}
	leadingZeros := 0
	for {
		if r.remaining() < 1 {
			r.fail(fmt.Errorf("%w: unterminated unsigned Exp-Golomb code", errBitstream))
			return 0
		}
		if r.u(1) == 1 {
			break
		}
		leadingZeros++
		if leadingZeros > 31 {
			r.fail(fmt.Errorf("%w: unsigned Exp-Golomb code is too long", errBitstream))
			return 0
		}
	}
	if leadingZeros == 0 {
		return 0
	}
	suffix := r.u(leadingZeros)
	return uint32((uint64(1)<<leadingZeros)-1+uint64(suffix)) & 0xffffffff
}

func (r *bitReader) se() int32 {
	codeNum := r.ue()
	if codeNum&1 != 0 {
		return int32((codeNum + 1) / 2)
	}
	return -int32(codeNum / 2)
}

func (r *bitReader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *bitReader) error() error {
	return r.err
}

func ceilLog2(n int) int {
	if n <= 1 {
		return 0
	}
	bits := 0
	for (1 << bits) < n {
		bits++
	}
	return bits
}
