package rtptime

import "fmt"

const (
	// Modulus is the size of the RTP timestamp space.
	Modulus uint64 = 1 << 32

	// HalfModulus is the first distance whose direction is ambiguous.
	HalfModulus uint32 = 1 << 31

	// MaxComparableDistance is the largest distance that can be ordered
	// unambiguously using 32-bit modular arithmetic.
	MaxComparableDistance uint32 = HalfModulus - 1
)

// ValidateMaxInterval checks that maxForward can be used to distinguish a
// plausible forward move from an out-of-order or ambiguous move.
func ValidateMaxInterval(maxForward uint32) error {
	if maxForward > MaxComparableDistance {
		return fmt.Errorf(
			"%w: got %d, want at most %d",
			ErrInvalidMaxInterval,
			maxForward,
			MaxComparableDistance,
		)
	}
	return nil
}

// ForwardDistance returns the unsigned modular distance from prev to curr.
//
// The subtraction is intentionally performed as uint32. For example, moving
// from 0xfffffff0 to 0x00000010 has a distance of 32, not a large negative
// number. This function does not decide whether the distance is plausible;
// use CheckForwardInterval for that.
func ForwardDistance(prev, curr uint32) uint32 {
	return curr - prev
}

// Compare reports the modular order of a relative to b.
//
// It returns 1 when a is newer than b, -1 when a is older, and 0 when they are
// equal. Exactly half a timestamp range apart is ambiguous and returns
// ErrAmbiguousDistance.
func Compare(a, b uint32) (int, error) {
	delta := a - b
	switch {
	case delta == 0:
		return 0, nil
	case delta == HalfModulus:
		return 0, fmt.Errorf("%w: a=%d b=%d", ErrAmbiguousDistance, a, b)
	case delta < HalfModulus:
		return 1, nil
	default:
		return -1, nil
	}
}

// IsNewer reports whether a is newer than b in modular timestamp order.
//
// A pair exactly half a timestamp range apart is ambiguous and returns false.
// Use Compare when the ambiguity must be reported to the caller.
func IsNewer(a, b uint32) bool {
	delta := a - b
	return delta != 0 && delta < HalfModulus
}

// CheckForwardInterval validates the modular distance from prev to curr.
//
// A distance is accepted only when it is no greater than maxForward. A new
// timestamp more than half a range behind prev is rejected as out of order
// before it can be mistaken for a large forward gap. That also means a gap of
// exactly half a range is rejected as ambiguous.
func CheckForwardInterval(prev, curr, maxForward uint32) (uint32, error) {
	if err := ValidateMaxInterval(maxForward); err != nil {
		return 0, err
	}

	delta := ForwardDistance(prev, curr)
	switch {
	case delta == 0:
		return 0, nil
	case delta == HalfModulus:
		return 0, fmt.Errorf(
			"%w: prev=%d curr=%d",
			ErrAmbiguousDistance,
			prev,
			curr,
		)
	case delta > HalfModulus:
		return 0, fmt.Errorf(
			"%w: prev=%d curr=%d backward_distance=%d",
			ErrOutOfOrder,
			prev,
			curr,
			Modulus-uint64(delta),
		)
	case delta > maxForward:
		return 0, fmt.Errorf(
			"%w: prev=%d curr=%d distance=%d maximum=%d",
			ErrForwardGapTooLarge,
			prev,
			curr,
			delta,
			maxForward,
		)
	default:
		return delta, nil
	}
}
