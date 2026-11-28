package rtptime

import (
	"errors"
	"math"
	"testing"
)

func newTestUnwrapper(t *testing.T, maxForward uint32) *Unwrapper {
	t.Helper()
	u, err := NewUnwrapper(maxForward)
	if err != nil {
		t.Fatalf("NewUnwrapper(%d) failed: %v", maxForward, err)
	}
	return u
}

func TestUnwrapAcrossWrap(t *testing.T) {
	u := newTestUnwrapper(t, 1024)

	first, err := u.Unwrap(0xfffffff0)
	if err != nil {
		t.Fatalf("first Unwrap failed: %v", err)
	}
	if want := uint64(0xfffffff0); first != want {
		t.Fatalf("first timestamp = %d, want %d", first, want)
	}

	second, err := u.Unwrap(0x00000010)
	if err != nil {
		t.Fatalf("wrapped Unwrap failed: %v", err)
	}
	if want := first + 32; second != want {
		t.Fatalf("wrapped timestamp = %d, want %d", second, want)
	}
}

func TestUnwrapContinuousWraps(t *testing.T) {
	const (
		start = uint32(0xffff0000)
		step  = uint32(0x01000000)
		count = 1000
	)
	u := newTestUnwrapper(t, step)

	for i := 0; i < count; i++ {
		raw := start + uint32(i)*step
		got, err := u.Unwrap(raw)
		if err != nil {
			t.Fatalf("Unwrap(%#x) at step %d failed: %v", raw, i, err)
		}
		want := uint64(start) + uint64(i)*uint64(step)
		if got != want {
			t.Fatalf(
				"Unwrap(%#x) at step %d = %d, want %d",
				raw,
				i,
				got,
				want,
			)
		}
	}
}

func TestUnwrapDuplicateTimestamp(t *testing.T) {
	u := newTestUnwrapper(t, 100)

	first, err := u.Unwrap(500)
	if err != nil {
		t.Fatalf("first Unwrap failed: %v", err)
	}
	duplicate, err := u.Unwrap(500)
	if err != nil {
		t.Fatalf("duplicate Unwrap failed: %v", err)
	}
	if duplicate != first {
		t.Fatalf("duplicate = %d, want %d", duplicate, first)
	}
}

func TestUnwrapRejectsBadPacketsWithoutStateChange(t *testing.T) {
	const maxForward = uint32(600)
	u := newTestUnwrapper(t, maxForward)

	if _, err := u.Unwrap(0xffffff00); err != nil {
		t.Fatalf("initial Unwrap failed: %v", err)
	}
	wrapped, err := u.Unwrap(0x00000100)
	if err != nil {
		t.Fatalf("wrapped Unwrap failed: %v", err)
	}
	lastExtended, lastRaw, ok := u.Last()
	if !ok || lastExtended != wrapped || lastRaw != 0x00000100 {
		t.Fatalf(
			"Last() = (%d, %#x, %v), want (%d, %#x, true)",
			lastExtended,
			lastRaw,
			ok,
			wrapped,
			0x00000100,
		)
	}

	if _, err := u.Unwrap(0xfffffff0); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("out-of-order error = %v, want ErrOutOfOrder", err)
	}
	assertLastUnchanged(t, u, lastExtended, lastRaw)

	if _, err := u.Unwrap(0x00000100 + maxForward + 1); !errors.Is(err, ErrForwardGapTooLarge) {
		t.Fatalf("large-gap error = %v, want ErrForwardGapTooLarge", err)
	}
	assertLastUnchanged(t, u, lastExtended, lastRaw)

	next, err := u.Unwrap(0x00000300)
	if err != nil {
		t.Fatalf("valid packet after bad packets failed: %v", err)
	}
	if want := wrapped + 0x200; next != want {
		t.Fatalf("next timestamp = %d, want %d", next, want)
	}
}

func TestUnwrapZeroMaximumOnlyAllowsDuplicates(t *testing.T) {
	u := newTestUnwrapper(t, 0)

	first, err := u.Unwrap(100)
	if err != nil {
		t.Fatalf("first Unwrap failed: %v", err)
	}
	if duplicate, err := u.Unwrap(100); err != nil || duplicate != first {
		t.Fatalf("duplicate = (%d, %v), want (%d, nil)", duplicate, err, first)
	}
	if _, err := u.Unwrap(101); !errors.Is(err, ErrForwardGapTooLarge) {
		t.Fatalf("error = %v, want ErrForwardGapTooLarge", err)
	}
}

func TestUnwrapRejectsInvalidMaximum(t *testing.T) {
	if _, err := NewUnwrapper(HalfModulus); !errors.Is(err, ErrInvalidMaxInterval) {
		t.Fatalf("error = %v, want ErrInvalidMaxInterval", err)
	}
}

func TestUnwrapReportsOverflowWithoutStateChange(t *testing.T) {
	u := &Unwrapper{
		maxForward: 100,
		lastRaw:    0,
		extended:   math.MaxUint64 - 10,
		started:    true,
	}

	if _, err := u.Unwrap(20); !errors.Is(err, ErrUnwrappedOverflow) {
		t.Fatalf("error = %v, want ErrUnwrappedOverflow", err)
	}
	assertLastUnchanged(t, u, math.MaxUint64-10, 0)
}

func TestUnwrapperResetStartsNewTimeline(t *testing.T) {
	u := newTestUnwrapper(t, 1000)
	if _, err := u.Unwrap(0xfffffff0); err != nil {
		t.Fatalf("initial Unwrap failed: %v", err)
	}
	if _, err := u.Unwrap(0x00000010); err != nil {
		t.Fatalf("wrapped Unwrap failed: %v", err)
	}

	u.Reset()
	if _, _, ok := u.Last(); ok {
		t.Fatal("Last reported state immediately after Reset")
	}
	got, err := u.Unwrap(7)
	if err != nil {
		t.Fatalf("Unwrap after Reset failed: %v", err)
	}
	if got != 7 {
		t.Fatalf("timestamp after Reset = %d, want 7", got)
	}
}

func assertLastUnchanged(t *testing.T, u *Unwrapper, extended uint64, raw uint32) {
	t.Helper()
	gotExtended, gotRaw, ok := u.Last()
	if !ok || gotExtended != extended || gotRaw != raw {
		t.Fatalf(
			"Last() = (%d, %#x, %v), want (%d, %#x, true)",
			gotExtended,
			gotRaw,
			ok,
			extended,
			raw,
		)
	}
}
