package vvc

import "fmt"

// BitReader reads bits MSB-first from a byte slice (RBSP data).
type BitReader struct {
	data []byte
	pos  int // bit position
}

func NewBitReader(data []byte) *BitReader { return &BitReader{data: data} }

// Pos returns the current bit position.
func (r *BitReader) Pos() int { return r.pos }

// MoreData reports whether unread bits remain.
func (r *BitReader) MoreData() bool { return r.pos < len(r.data)*8 }

func (r *BitReader) U1() (uint32, error) {
	if r.pos+1 > len(r.data)*8 {
		return 0, fmt.Errorf("bitreader: read past end at bit %d", r.pos)
	}
	b := (r.data[r.pos/8] >> (7 - uint(r.pos%8))) & 1
	r.pos++
	return uint32(b), nil
}

// U reads n bits (0 <= n <= 32).
func (r *BitReader) U(n int) (uint32, error) {
	if n < 0 || n > 32 {
		return 0, fmt.Errorf("bitreader: invalid width %d", n)
	}
	var v uint32
	for i := 0; i < n; i++ {
		bit, err := r.U1()
		if err != nil {
			return 0, err
		}
		v = v<<1 | bit
	}
	return v, nil
}

// UE reads an unsigned Exp-Golomb code ue(v).
func (r *BitReader) UE() (uint32, error) {
	zeros := 0
	for {
		bit, err := r.U1()
		if err != nil {
			return 0, fmt.Errorf("bitreader: ue(v) truncated: %w", err)
		}
		if bit == 1 {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, fmt.Errorf("bitreader: ue(v) prefix too long (%d)", zeros)
		}
	}
	if zeros == 0 {
		return 0, nil
	}
	suffix, err := r.U(zeros)
	if err != nil {
		return 0, err
	}
	return (1 << zeros) - 1 + suffix, nil
}

// SE reads a signed Exp-Golomb code se(v).
func (r *BitReader) SE() (int32, error) {
	k, err := r.UE()
	if err != nil {
		return 0, err
	}
	if k%2 == 0 {
		return -int32(k / 2), nil
	}
	return int32(k+1) / 2, nil
}

// BitWriter appends bits MSB-first.
type BitWriter struct {
	buf []byte
	nb  int // bits used in last byte
}

func (w *BitWriter) U1(v uint32) {
	if w.nb == 0 {
		w.buf = append(w.buf, 0)
	}
	if v&1 == 1 {
		w.buf[len(w.buf)-1] |= 1 << (7 - uint(w.nb))
	}
	w.nb = (w.nb + 1) % 8
}

// U writes the n low bits of v.
func (w *BitWriter) U(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		w.U1(v >> uint(i))
	}
}

// UE writes an unsigned Exp-Golomb code.
func (w *BitWriter) UE(v uint32) {
	codeNum := v + 1
	nbits := 0
	for t := codeNum; t > 0; t >>= 1 {
		nbits++
	}
	w.U(0, nbits-1)
	w.U(codeNum, nbits)
}

// SE writes a signed Exp-Golomb code.
func (w *BitWriter) SE(v int32) {
	var k uint32
	if v <= 0 {
		k = uint32(-2 * v)
	} else {
		k = uint32(2*v - 1)
	}
	w.UE(k)
}

// WriteRBSPTrailing appends rbsp_stop_one_bit and zero padding to byte-align.
func (w *BitWriter) WriteRBSPTrailing() {
	w.U1(1)
	for w.nb != 0 {
		w.U1(0)
	}
}

// Bytes returns the written bytes (call after WriteRBSPTrailing for RBSP data).
func (w *BitWriter) Bytes() []byte { return w.buf }

// CeilLog2 returns ceil(log2(x)); 0 for x <= 1.
func CeilLog2(x uint32) int {
	n := 0
	v := uint32(1)
	for v < x {
		v <<= 1
		n++
	}
	return n
}
