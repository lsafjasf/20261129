package hevc

import "fmt"

type BitWriter struct {
	data []byte
	pos  int
}

func (w *BitWriter) BitLen() int { return w.pos }

func (w *BitWriter) WriteBit(v bool) {
	if w.pos%8 == 0 {
		w.data = append(w.data, 0)
	}
	if v {
		w.data[w.pos/8] |= 1 << uint(7-w.pos%8)
	}
	w.pos++
}

func (w *BitWriter) WriteBits(v uint64, n int) error {
	if n < 0 || n > 64 {
		return fmt.Errorf("invalid bit count %d", n)
	}
	for i := n - 1; i >= 0; i-- {
		w.WriteBit((v>>uint(i))&1 != 0)
	}
	return nil
}

func (w *BitWriter) WriteUE(v uint32) error {
	codeNum := uint64(v) + 1
	bits := 0
	for x := codeNum; x > 1; x >>= 1 {
		bits++
	}
	if err := w.WriteBits(0, bits); err != nil {
		return err
	}
	return w.WriteBits(codeNum, bits+1)
}

func (w *BitWriter) WriteSE(v int32) error {
	var code uint32
	if v <= 0 {
		code = uint32(-v) * 2
	} else {
		code = uint32(v)*2 - 1
	}
	return w.WriteUE(code)
}

func (w *BitWriter) WriteByteAlignment() error {
	w.WriteBit(true)
	for w.pos%8 != 0 {
		w.WriteBit(false)
	}
	return nil
}

func (w *BitWriter) Bytes() []byte {
	return append([]byte(nil), w.data...)
}

func CopyBitRange(w *BitWriter, src []byte, start, end int) error {
	if start < 0 || end < start || end > len(src)*8 {
		return fmt.Errorf("invalid bit range %d..%d for %d-byte RBSP", start, end, len(src))
	}
	for pos := start; pos < end; pos++ {
		w.WriteBit(bitAt(src, pos) != 0)
	}
	return nil
}

func BitAt(src []byte, pos int) bool { return bitAt(src, pos) != 0 }
