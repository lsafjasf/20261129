package hevc

import (
	"errors"
	"fmt"
)

var (
	ErrUnexpectedEOF = errors.New("unexpected end of RBSP")
	ErrInvalidUE     = errors.New("invalid Exp-Golomb code")
)

// BitReader reads an RBSP. Emulation-prevention bytes must already be removed.
type BitReader struct {
	data []byte
	pos  int
}

func NewBitReader(data []byte) *BitReader {
	return &BitReader{data: data}
}

func (r *BitReader) Position() int { return r.pos }
func (r *BitReader) Remaining() int {
	if r.pos >= len(r.data)*8 {
		return 0
	}
	return len(r.data)*8 - r.pos
}

func (r *BitReader) Bit() (uint64, error) {
	if r.pos >= len(r.data)*8 {
		return 0, ErrUnexpectedEOF
	}
	v := uint64((r.data[r.pos/8] >> uint(7-r.pos%8)) & 1)
	r.pos++
	return v, nil
}

func (r *BitReader) Bits(n int) (uint64, error) {
	if n < 0 || n > 64 {
		return 0, fmt.Errorf("invalid bit count %d", n)
	}
	if r.pos+n > len(r.data)*8 {
		return 0, ErrUnexpectedEOF
	}
	var v uint64
	for i := 0; i < n; i++ {
		v = (v << 1) | uint64((r.data[r.pos/8]>>uint(7-r.pos%8))&1)
		r.pos++
	}
	return v, nil
}

func (r *BitReader) Skip(n int) error {
	if n < 0 || r.pos+n > len(r.data)*8 {
		return ErrUnexpectedEOF
	}
	r.pos += n
	return nil
}

func (r *BitReader) UE() (uint32, error) {
	zeros := 0
	for {
		b, err := r.Bit()
		if err != nil {
			return 0, err
		}
		if b != 0 {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, ErrInvalidUE
		}
	}
	if zeros == 0 {
		return 0, nil
	}
	suffix, err := r.Bits(zeros)
	if err != nil {
		return 0, err
	}
	return uint32((uint64(1)<<uint(zeros))-1) + uint32(suffix), nil
}

func (r *BitReader) SE() (int32, error) {
	v, err := r.UE()
	if err != nil {
		return 0, err
	}
	if v&1 == 0 {
		return -int32(v / 2), nil
	}
	return int32((v + 1) / 2), nil
}

func (r *BitReader) Align() error {
	rem := r.pos % 8
	if rem == 0 {
		return nil
	}
	return r.Skip(8 - rem)
}

func (r *BitReader) ByteAligned() bool { return r.pos%8 == 0 }

// ReadByteAlignment parses byte_alignment(): one '1' bit followed by zeros.
func (r *BitReader) ReadByteAlignment() error {
	b, err := r.Bit()
	if err != nil {
		return err
	}
	if b != 1 {
		return errors.New("byte_alignment bit is not 1")
	}
	for !r.ByteAligned() {
		b, err = r.Bit()
		if err != nil {
			return err
		}
		if b != 0 {
			return errors.New("non-zero byte_alignment padding bit")
		}
	}
	return nil
}

// MoreRBSPData reports whether at least one data bit remains before the
// rbsp_stop_one_bit. It intentionally does not validate the stop bit.
func (r *BitReader) MoreRBSPData() bool {
	total := len(r.data) * 8
	last := total - 1
	for last >= r.pos && bitAt(r.data, last) == 0 {
		last--
	}
	return last > r.pos
}

func bitAt(data []byte, pos int) uint64 {
	return uint64((data[pos/8] >> uint(7-pos%8)) & 1)
}
