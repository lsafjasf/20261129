package rtptime

import (
	"fmt"
	"math"
)

// Unwrapper extends a stream of 32-bit RTP timestamps into a monotonically
// increasing 64-bit timeline.
//
// Each audio or video stream needs its own Unwrapper. Do not compare raw
// timestamps from different streams without first accounting for their
// independent clock rates and random initial offsets.
type Unwrapper struct {
	maxForward uint32
	lastRaw    uint32
	extended   uint64
	started    bool
}

// NewUnwrapper creates an unwrapper that accepts packet-to-packet forward
// intervals up to maxForward timestamp ticks. The limit must be smaller than
// half the 32-bit range; a value of zero accepts only duplicate timestamps.
func NewUnwrapper(maxForward uint32) (*Unwrapper, error) {
	if err := ValidateMaxInterval(maxForward); err != nil {
		return nil, err
	}
	return &Unwrapper{maxForward: maxForward}, nil
}

// Unwrap records ts and returns its extended 64-bit value.
//
// The first timestamp maps to uint64(ts). Later timestamps are extended using
// unsigned modular arithmetic, so 0xfffffff0 followed by 0x00000010 advances
// by 32 rather than moving backwards.
//
// A duplicate timestamp is accepted and returns the current extended value.
// Out-of-order timestamps and forward gaps larger than maxForward are rejected
// without changing the unwrapper's state, allowing a later valid packet to be
// processed normally.
func (u *Unwrapper) Unwrap(ts uint32) (uint64, error) {
	if !u.started {
		u.started = true
		u.lastRaw = ts
		u.extended = uint64(ts)
		return u.extended, nil
	}

	delta, err := CheckForwardInterval(u.lastRaw, ts, u.maxForward)
	if err != nil {
		return 0, err
	}
	if uint64(delta) > math.MaxUint64-u.extended {
		return 0, fmt.Errorf(
			"%w: current=%d delta=%d",
			ErrUnwrappedOverflow,
			u.extended,
			delta,
		)
	}

	u.extended += uint64(delta)
	u.lastRaw = ts
	return u.extended, nil
}

// Last returns the most recently accepted extended timestamp and raw
// timestamp. ok is false before the first successful call to Unwrap.
func (u *Unwrapper) Last() (extended uint64, raw uint32, ok bool) {
	return u.extended, u.lastRaw, u.started
}

// MaxForwardInterval returns the configured maximum packet-to-packet forward
// interval.
func (u *Unwrapper) MaxForwardInterval() uint32 {
	return u.maxForward
}

// Reset forgets the current timeline. The next Unwrap call starts a new
// timeline and maps its timestamp directly to uint64(timestamp).
func (u *Unwrapper) Reset() {
	u.lastRaw = 0
	u.extended = 0
	u.started = false
}
