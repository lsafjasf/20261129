package vp9seg

// bitWriter writes bits MSB-first, mirroring bitReader.
type bitWriter struct {
	buf []byte
	cur byte
	n   uint8
}

func (w *bitWriter) Bit(b int) {
	w.cur = w.cur<<1 | byte(b&1)
	w.n++
	if w.n == 8 {
		w.buf = append(w.buf, w.cur)
		w.cur, w.n = 0, 0
	}
}

func (w *bitWriter) Bits(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		w.Bit(int(v>>i) & 1)
	}
}

func (w *bitWriter) SignedBits(v, n int) {
	if v < 0 {
		w.Bits(uint32(-v), n)
		w.Bit(1)
	} else {
		w.Bits(uint32(v), n)
		w.Bit(0)
	}
}

func (w *bitWriter) Bytes() []byte {
	out := make([]byte, len(w.buf), len(w.buf)+1)
	copy(out, w.buf)
	if w.n > 0 {
		out = append(out, w.cur<<(8-w.n))
	}
	return out
}

// boolEncoder is a VP9 boolean arithmetic encoder (RFC 6386 style), used to
// produce compressed test streams for BoolDecoder.
type boolEncoder struct {
	buf      []byte
	bottom   uint32
	range_   uint32
	bitCount int
}

func newBoolEncoder() *boolEncoder {
	return &boolEncoder{range_: 255, bitCount: 24}
}

func (e *boolEncoder) carry() {
	i := len(e.buf) - 1
	for i >= 0 && e.buf[i] == 255 {
		e.buf[i] = 0
		i--
	}
	if i >= 0 {
		e.buf[i]++
	}
}

func (e *boolEncoder) Bool(bit int, prob uint8) {
	split := uint32(1) + (((e.range_ - 1) * uint32(prob)) >> 8)
	if bit != 0 {
		e.bottom += split
		e.range_ -= split
	} else {
		e.range_ = split
	}
	for e.range_ < 128 {
		e.range_ <<= 1
		if e.bottom&(1<<31) != 0 {
			e.carry()
		}
		e.bottom <<= 1
		e.bitCount--
		if e.bitCount == 0 {
			e.buf = append(e.buf, byte(e.bottom>>24))
			e.bottom &= (1 << 24) - 1
			e.bitCount = 8
		}
	}
}

// Bytes flushes the encoder and returns the compressed chunk.
func (e *boolEncoder) Bytes() []byte {
	for i := 0; i < 32; i++ {
		e.Bool(0, 128)
	}
	return e.buf
}
