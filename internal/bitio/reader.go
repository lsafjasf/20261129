// Package bitio provides the MSB-first bit reading and writing primitives used
// by the AV1 low-overhead bitstream format.
package bitio

import (
	"errors"
	"fmt"
)

var ErrOverrun = errors.New("bitstream overrun")

// Reader reads bits most-significant-bit first.
type Reader struct {
	data []byte
	pos  int
	err  error
}

func NewReader(data []byte) *Reader {
	return &Reader{data: data}
}

func (r *Reader) Position() int {
	return r.pos
}

func (r *Reader) Len() int {
	return len(r.data) * 8
}

func (r *Reader) Remaining() int {
	return r.Len() - r.pos
}

func (r *Reader) Err() error {
	return r.err
}

func (r *Reader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format+": %w", append(args, ErrOverrun)...)
	}
}

func (r *Reader) Bit() uint32 {
	if r.err != nil {
		return 0
	}
	if r.pos >= r.Len() {
		r.fail("read bit at %d", r.pos)
		return 0
	}
	value := (r.data[r.pos>>3] >> (7 - uint(r.pos&7))) & 1
	r.pos++
	return uint32(value)
}

func (r *Reader) Bits(n int) uint64 {
	if n < 0 || n > 64 {
		r.fail("invalid bit count %d", n)
		return 0
	}
	if r.err != nil {
		return 0
	}
	if n > r.Remaining() {
		r.fail("read %d bits at %d", n, r.pos)
		return 0
	}
	var value uint64
	for range n {
		value = value<<1 | uint64(r.Bit())
	}
	return value
}

func (r *Reader) Signed(n int) int32 {
	value := r.Bits(n)
	if n == 0 {
		return 0
	}
	sign := uint64(1) << (n - 1)
	if value&sign != 0 {
		return int32(int64(value) - int64(uint64(1)<<n))
	}
	return int32(value)
}

func (r *Reader) Skip(n int) {
	if n < 0 {
		r.fail("invalid skip %d", n)
		return
	}
	if n > r.Remaining() {
		r.fail("skip %d bits at %d", n, r.pos)
		return
	}
	r.pos += n
}

// CheckTrailingBits consumes the trailing_one_bit and any zero padding.
func (r *Reader) CheckTrailingBits() error {
	if r.err != nil {
		return r.err
	}
	if r.Bit() != 1 {
		return fmt.Errorf("missing trailing one bit at %d", r.pos-1)
	}
	for r.pos%8 != 0 {
		if r.Bit() != 0 {
			return fmt.Errorf("non-zero trailing padding at %d", r.pos-1)
		}
	}
	return r.err
}

// Subexp reads the AV1 subexp-coded integer used by global motion fields.
func (r *Reader) Subexp(ref int32, n uint32) int32 {
	return int32(r.subexpU(uint32(int64(ref)+(1<<n)), 2<<n)) - int32(1<<n)
}

func (r *Reader) Uniform(max uint32) uint32 {
	return r.uniform(max)
}

func (r *Reader) subexpU(ref, n uint32) uint32 {
	var v uint32
	for i := 0; ; i++ {
		b := 3
		if i != 0 {
			b = 3 + i - 1
		}
		if uint64(n) < uint64(v)+3*(uint64(1)<<b) {
			v += r.uniform(n - v + 1)
			break
		}
		if r.Bit() == 0 {
			v += uint32(r.Bits(b))
			break
		}
		v += 1 << b
	}
	if ref*2 <= n {
		return invRecenter(ref, v)
	}
	return n - invRecenter(n-ref, v)
}

func (r *Reader) uniform(max uint32) uint32 {
	if max <= 1 {
		return 0
	}
	l := ulog2(max) + 1
	m := (uint32(1) << l) - max
	v := uint32(r.Bits(l - 1))
	if v < m {
		return v
	}
	return (v << 1) - m + r.Bit()
}

func invRecenter(r, v uint32) uint32 {
	switch {
	case v > r<<1:
		return v
	case v&1 == 0:
		return (v >> 1) + r
	default:
		return r - ((v + 1) >> 1)
	}
}

func ulog2(v uint32) int {
	n := 0
	for v > 1 {
		v >>= 1
		n++
	}
	return n
}
