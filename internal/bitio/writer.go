package bitio

import "fmt"

// Writer writes bits most-significant-bit first.
type Writer struct {
	data []byte
	pos  int
}

func (w *Writer) Position() int {
	return w.pos
}

func (w *Writer) Bit(v uint32) {
	if w.pos&7 == 0 {
		w.data = append(w.data, 0)
	}
	if v&1 != 0 {
		w.data[len(w.data)-1] |= 1 << (7 - uint(w.pos&7))
	}
	w.pos++
}

func (w *Writer) Bits(v uint64, n int) {
	if n < 0 || n > 64 {
		panic(fmt.Sprintf("bitio: invalid bit count %d", n))
	}
	for i := n - 1; i >= 0; i-- {
		w.Bit(uint32(v >> i))
	}
}

// AppendBits copies [start,end) from src into w.
func (w *Writer) AppendBits(src []byte, start, end int) {
	for pos := start; pos < end; pos++ {
		w.Bit(uint32((src[pos>>3] >> (7 - uint(pos&7))) & 1))
	}
}

// AppendBytes appends a byte-aligned raw payload.
func (w *Writer) AppendBytes(data []byte) {
	if w.pos&7 != 0 {
		panic("bitio: AppendBytes requires byte alignment")
	}
	w.data = append(w.data, data...)
	w.pos += len(data) * 8
}

// AlignToByte pads with zero bits.
func (w *Writer) AlignToByte() {
	for w.pos&7 != 0 {
		w.Bit(0)
	}
}

// TrailingBits writes trailing_one_bit followed by zero padding.
func (w *Writer) TrailingBits() {
	w.Bit(1)
	w.AlignToByte()
}

func (w *Writer) Bytes() []byte {
	return w.data
}
