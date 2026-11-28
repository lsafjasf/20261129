package emsg

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"math/bits"
	"time"
)

var (
	// ErrInvalidTimescale means a media time cannot be interpreted without a
	// positive timescale.
	ErrInvalidTimescale = errors.New("emsg: timescale must be positive")

	// ErrTimeOverflow means an event interval exceeds the media-time range.
	ErrTimeOverflow = errors.New("emsg: media time overflow")
)

// MediaTime is a presentation time expressed in integer ticks. Keeping the
// timescale attached to the value avoids the rounding errors introduced by
// converting every source to seconds or nanoseconds first.
type MediaTime struct {
	Value     uint64
	Timescale uint32
}

// NewMediaTime creates a media time. A zero timescale is invalid.
func NewMediaTime(value uint64, timescale uint32) MediaTime {
	return MediaTime{Value: value, Timescale: timescale}
}

// Valid reports whether the media time has a usable timescale.
func (t MediaTime) Valid() bool {
	return t.Timescale != 0
}

// Compare returns -1, 0, or 1 when t is before, equal to, or after other.
// Both operands must be valid. The multiplication is performed as a 128-bit
// operation, so comparing different timescales does not overflow.
func (t MediaTime) Compare(other MediaTime) int {
	if !t.Valid() || !other.Valid() {
		return 0
	}
	if t.Timescale == other.Timescale {
		switch {
		case t.Value < other.Value:
			return -1
		case t.Value > other.Value:
			return 1
		default:
			return 0
		}
	}

	tHi, tLo := bits.Mul64(t.Value, uint64(other.Timescale))
	oHi, oLo := bits.Mul64(other.Value, uint64(t.Timescale))
	switch {
	case tHi < oHi:
		return -1
	case tHi > oHi:
		return 1
	case tLo < oLo:
		return -1
	case tLo > oLo:
		return 1
	default:
		return 0
	}
}

// Before reports whether t is earlier than other.
func (t MediaTime) Before(other MediaTime) bool {
	return t.Compare(other) < 0
}

// Duration converts the media time to a wall-clock duration. Values are
// truncated to the nanosecond grid.
func (t MediaTime) Duration() (time.Duration, error) {
	if !t.Valid() {
		return 0, ErrInvalidTimescale
	}
	if t.Value > uint64(math.MaxInt64) {
		return 0, ErrTimeOverflow
	}
	seconds := t.Value / uint64(t.Timescale)
	if seconds > uint64(math.MaxInt64)/uint64(time.Second) {
		return 0, ErrTimeOverflow
	}
	remainder := t.Value % uint64(t.Timescale)
	nanos := remainder * uint64(time.Second) / uint64(t.Timescale)
	return time.Duration(seconds)*time.Second + time.Duration(nanos), nil
}

// Seconds returns the media time as seconds. It is intended for display and
// diagnostics; scheduling decisions use Compare instead.
func (t MediaTime) Seconds() float64 {
	if !t.Valid() {
		return 0
	}
	return float64(t.Value) / float64(t.Timescale)
}

func (t MediaTime) String() string {
	if !t.Valid() {
		return "invalid"
	}
	return fmt.Sprintf("%d/%d", t.Value, t.Timescale)
}

// Event is one ISO/IEC 23009-1 event message. PresentationTime is absolute
// presentation time in the event's timescale. For version 0 boxes it is the
// segment start plus presentation_time_delta; PresentationTimeDelta retains
// the original on-wire value.
type Event struct {
	Scheme                string
	Value                 string
	Timescale             uint32
	PresentationTime      uint64
	PresentationTimeDelta uint32
	Duration              uint64
	ID                    uint32
	Data                  []byte
	Version               uint8
}

// SchemeIDURI returns the event scheme identifier (scheme_id_uri on the wire).
func (e Event) SchemeIDURI() string {
	return e.Scheme
}

// Start returns the event's presentation time as a media time.
func (e Event) Start() MediaTime {
	return MediaTime{Value: e.PresentationTime, Timescale: e.Timescale}
}

// End returns the media time at which a non-zero duration ends. Instantaneous
// events return their start time together with instant=true.
func (e Event) End() (end MediaTime, instant bool, err error) {
	if !e.Start().Valid() {
		return MediaTime{}, false, ErrInvalidTimescale
	}
	if e.Duration == 0 {
		return e.Start(), true, nil
	}
	if e.Duration > math.MaxUint64-e.PresentationTime {
		return MediaTime{}, false, ErrTimeOverflow
	}
	return MediaTime{
		Value:     e.PresentationTime + e.Duration,
		Timescale: e.Timescale,
	}, false, nil
}

// DedupKey identifies a logical event, not a physical box occurrence. A
// non-zero ID is unique within an event scheme, so scheme+ID is sufficient.
// When ID is zero, the full semantic event is used instead.
func (e Event) DedupKey() string {
	h := sha256.New()
	hashString(h, e.Scheme)
	if e.ID != 0 {
		hashUint64(h, uint64(e.ID))
	} else {
		hashString(h, e.Value)
		hashString(h, reducedFraction(e.PresentationTime, e.Timescale))
		hashString(h, reducedFraction(e.Duration, e.Timescale))
		hashBytes(h, e.Data)
	}
	return string(h.Sum(nil))
}

func hashString(h hash.Hash, value string) {
	hashUint64(h, uint64(len(value)))
	_, _ = h.Write([]byte(value))
}

func hashBytes(h hash.Hash, value []byte) {
	hashUint64(h, uint64(len(value)))
	_, _ = h.Write(value)
}

func hashUint64(h hash.Hash, value uint64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], value)
	_, _ = h.Write(buf[:])
}

func reducedFraction(value uint64, timescale uint32) string {
	if timescale == 0 {
		return fmt.Sprintf("%d/0", value)
	}
	divisor := gcd(value, uint64(timescale))
	if divisor == 0 {
		divisor = 1
	}
	return fmt.Sprintf("%d/%d", value/divisor, uint64(timescale)/divisor)
}

func gcd(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
