package vp9seg

import (
	"math/rand"
	"testing"
)

func TestBoolRoundTrip(t *testing.T) {
	rnd := rand.New(rand.NewSource(42))
	enc := newBoolEncoder()
	enc.Bool(0, 128) // marker bit
	type sym struct {
		bit  int
		prob uint8
	}
	var want []sym
	for i := 0; i < 2000; i++ {
		prob := uint8(1 + rnd.Intn(255))
		bit := rnd.Intn(2)
		want = append(want, sym{bit, prob})
		enc.Bool(bit, prob)
	}
	data := enc.Bytes()

	dec, err := NewBoolDecoder(data)
	if err != nil {
		t.Fatalf("NewBoolDecoder: %v", err)
	}
	for i, s := range want {
		if got := dec.Bool(s.prob); got != s.bit {
			t.Fatalf("bit %d: got %d, want %d", i, got, s.bit)
		}
	}
}

func TestBoolMarkerError(t *testing.T) {
	enc := newBoolEncoder()
	enc.Bool(1, 128) // invalid marker
	if _, err := NewBoolDecoder(enc.Bytes()); err != ErrBoolMarker {
		t.Fatalf("got %v, want ErrBoolMarker", err)
	}
}

func TestBoolLiteralRoundTrip(t *testing.T) {
	enc := newBoolEncoder()
	enc.Bool(0, 128)
	vals := []int{0, 1, 5, 255, 128, 7}
	for _, v := range vals {
		for i := 7; i >= 0; i-- {
			enc.Bool((v>>i)&1, 128)
		}
	}
	dec, err := NewBoolDecoder(enc.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range vals {
		if got := dec.Literal(8); got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
	}
}

func TestSegmentTreeShape(t *testing.T) {
	probs := []uint8{255, 255, 255, 255, 255, 255, 255}
	// With prob 255 the first branch is always taken: walks 0 -> 2 -> 6 -> 0.
	enc := newBoolEncoder()
	enc.Bool(0, 128)
	for i := 0; i < 3; i++ {
		enc.Bool(0, 255)
	}
	dec, err := NewBoolDecoder(enc.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if id := dec.Tree(segmentTree, probs); id != 0 {
		t.Fatalf("got segment %d, want 0", id)
	}
	// All-ones path: 0 -> 4 -> 12 -> -7 gives segment 7.
	enc2 := newBoolEncoder()
	enc2.Bool(0, 128)
	for i := 0; i < 3; i++ {
		enc2.Bool(1, 255)
	}
	dec2, err := NewBoolDecoder(enc2.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if id := dec2.Tree(segmentTree, probs); id != 7 {
		t.Fatalf("got segment %d, want 7", id)
	}
}
