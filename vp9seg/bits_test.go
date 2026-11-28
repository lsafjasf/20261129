package vp9seg

import "testing"

func TestBitReaderMSBFirst(t *testing.T) {
	// 0b10110000: first bit 1, then 0, then 11, then 4 zero bits.
	r := newBitReader([]byte{0xB0})
	for i, want := range []int{1, 0, 1, 1, 0, 0, 0, 0} {
		got, err := r.Bit()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("bit %d = %d, want %d", i, got, want)
		}
	}
	if _, err := r.Bit(); err != ErrUnexpectedEOF {
		t.Fatalf("got %v, want ErrUnexpectedEOF", err)
	}
}

func TestBitReaderMultiByte(t *testing.T) {
	r := newBitReader([]byte{0x49, 0x83, 0x42})
	v, err := r.Bits(24)
	if err != nil {
		t.Fatal(err)
	}
	if v != 0x498342 {
		t.Fatalf("got %#x, want 0x498342", v)
	}
	if r.ByteOffset() != 3 {
		t.Fatalf("ByteOffset = %d, want 3", r.ByteOffset())
	}
}

func TestBitReaderSigned(t *testing.T) {
	w := &bitWriter{}
	w.SignedBits(-10, 8)
	w.SignedBits(20, 8)
	r := newBitReader(w.Bytes())
	if v, err := r.SignedBits(8); err != nil || v != -10 {
		t.Fatalf("got %d, %v; want -10", v, err)
	}
	if v, err := r.SignedBits(8); err != nil || v != 20 {
		t.Fatalf("got %d, %v; want 20", v, err)
	}
}
