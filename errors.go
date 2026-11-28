package rtptime

import "errors"

var (
	// ErrInvalidMaxInterval means the configured maximum cannot be compared
	// unambiguously in a 32-bit modular timestamp space.
	ErrInvalidMaxInterval = errors.New("rtptime: invalid maximum forward interval")

	// ErrOutOfOrder means the new timestamp precedes the reference timestamp.
	ErrOutOfOrder = errors.New("rtptime: timestamp is out of order")

	// ErrForwardGapTooLarge means the timestamp moved forward by more than the
	// configured maximum reasonable interval.
	ErrForwardGapTooLarge = errors.New("rtptime: forward interval exceeds maximum")

	// ErrAmbiguousDistance means two timestamps are exactly half a modular
	// range apart. In that case their order cannot be determined from the
	// 32-bit values alone.
	ErrAmbiguousDistance = errors.New("rtptime: timestamps are half-range apart")

	// ErrUnwrappedOverflow means extending the timestamp into 64 bits would
	// overflow.
	ErrUnwrappedOverflow = errors.New("rtptime: unwrapped timestamp overflow")
)
