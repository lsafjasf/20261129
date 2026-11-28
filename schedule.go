package trickplay

import (
	"fmt"
	"math"
	"time"
)

// TrickPlayFrame is one scheduled thumbnail request. WallTime is relative to
// the start of the drag. Target is the exact main-timeline position calculated
// from WallTime and the rate.
type TrickPlayFrame struct {
	WallTime  time.Duration
	Target    time.Duration
	Thumbnail Thumbnail
}

// ScheduleOptions controls trick-play schedule generation.
type ScheduleOptions struct {
	// Rate is the drag or playback multiplier. It must be finite and positive.
	Rate float64
	// Interval is the wall-clock interval between thumbnail requests. A zero
	// interval emits one request for every timeline entry (one per GOP
	// position). A non-zero interval samples the main timeline at
	// Interval*Rate spacing.
	Interval  time.Duration
	Preferred Resolution
}

// Schedule builds a multiplier-aware thumbnail table. Every wall-clock tick is
// converted to a fresh main-timeline target using its absolute offset, so GOP
// count and previous frame durations never participate in the calculation.
func (tl *Timeline) Schedule(opts ScheduleOptions) ([]TrickPlayFrame, error) {
	if tl == nil || len(tl.Entries) == 0 {
		return nil, fmt.Errorf("trickplay: nil or empty timeline")
	}
	if !validRate(opts.Rate) {
		return nil, fmt.Errorf("trickplay: rate must be finite and positive")
	}
	if opts.Interval < 0 {
		return nil, fmt.Errorf("trickplay: interval must not be negative")
	}

	if opts.Interval == 0 {
		return tl.scheduleEntries(opts)
	}
	return tl.scheduleInterval(opts)
}

func (tl *Timeline) scheduleEntries(opts ScheduleOptions) ([]TrickPlayFrame, error) {
	frames := make([]TrickPlayFrame, 0, len(tl.Entries))
	for _, entry := range tl.Entries {
		wall, err := WallDurationFor(entry.MainTime, opts.Rate)
		if err != nil {
			return nil, err
		}
		thumbnail, ok := tl.At(entry.MainTime, opts.Preferred)
		if !ok {
			return nil, fmt.Errorf("trickplay: cannot resolve entry at %s", entry.MainTime)
		}
		frames = append(frames, TrickPlayFrame{
			WallTime:  wall,
			Target:    entry.MainTime,
			Thumbnail: thumbnail,
		})
	}
	return frames, nil
}

func (tl *Timeline) scheduleInterval(opts ScheduleOptions) ([]TrickPlayFrame, error) {
	lastWall, err := WallDurationFor(tl.Duration, opts.Rate)
	if err != nil {
		return nil, err
	}
	frames := make([]TrickPlayFrame, 0)
	for wall := time.Duration(0); wall < lastWall; {
		target, scaleErr := MediaDurationFor(wall, opts.Rate)
		if scaleErr != nil {
			return nil, scaleErr
		}
		if target >= tl.Duration {
			break
		}
		thumbnail, ok := tl.At(target, opts.Preferred)
		if !ok {
			break
		}
		frames = append(frames, TrickPlayFrame{
			WallTime:  wall,
			Target:    target,
			Thumbnail: thumbnail,
		})
		if opts.Interval > lastWall-wall {
			break
		}
		wall += opts.Interval
	}
	return frames, nil
}

// MediaDurationFor converts a wall-clock duration to media duration at rate.
func MediaDurationFor(wall time.Duration, rate float64) (time.Duration, error) {
	if !validRate(rate) {
		return 0, fmt.Errorf("trickplay: rate must be finite and positive")
	}
	return scaleDuration(wall, rate)
}

// WallDurationFor converts a main-timeline duration to wall-clock duration at
// rate. It is the inverse of MediaDurationFor.
func WallDurationFor(media time.Duration, rate float64) (time.Duration, error) {
	if !validRate(rate) {
		return 0, fmt.Errorf("trickplay: rate must be finite and positive")
	}
	return scaleDuration(media, 1/rate)
}

func validRate(rate float64) bool {
	return rate > 0 && !math.IsInf(rate, 0) && !math.IsNaN(rate)
}

func scaleDuration(value time.Duration, factor float64) (time.Duration, error) {
	if value == 0 {
		return 0, nil
	}
	const durationLimit = float64(1 << 63)
	scaled := float64(value) * factor
	if math.IsNaN(scaled) || math.IsInf(scaled, 0) ||
		scaled >= durationLimit || scaled < -durationLimit {
		return 0, fmt.Errorf("trickplay: scaled duration overflows time.Duration")
	}
	return time.Duration(math.Round(scaled)), nil
}

// Scrubber maps elapsed wall time during one drag to the main timeline. It
// keeps a fixed media anchor and never accumulates per-frame deltas.
type Scrubber struct {
	timeline  *Timeline
	rate      float64
	anchor    time.Duration
	preferred Resolution
}

// NewScrubber starts a drag at mediaStart. elapsed values passed to SeekWall
// are measured from this point.
func NewScrubber(timeline *Timeline, rate float64, mediaStart time.Duration) (*Scrubber, error) {
	if timeline == nil || len(timeline.Entries) == 0 {
		return nil, fmt.Errorf("trickplay: nil or empty timeline")
	}
	if !validRate(rate) {
		return nil, fmt.Errorf("trickplay: rate must be finite and positive")
	}
	if mediaStart < 0 || mediaStart >= timeline.Duration {
		return nil, fmt.Errorf("trickplay: media start is outside the timeline")
	}
	return &Scrubber{timeline: timeline, rate: rate, anchor: mediaStart}, nil
}

// SetRate changes the multiplier for subsequent seeks.
func (s *Scrubber) SetRate(rate float64) error {
	if !validRate(rate) {
		return fmt.Errorf("trickplay: rate must be finite and positive")
	}
	s.rate = rate
	return nil
}

// SetPreferredResolution changes the resolution preference for subsequent
// seeks. It does not alter the media anchor.
func (s *Scrubber) SetPreferredResolution(preferred Resolution) {
	s.preferred = preferred
}

// SeekWall maps elapsed wall time to media time and returns the corresponding
// I-frame. Calling it repeatedly with cumulative elapsed values is safe: the
// target is always recalculated from anchor.
func (s *Scrubber) SeekWall(elapsed time.Duration) (Thumbnail, bool) {
	delta, err := MediaDurationFor(elapsed, s.rate)
	if err != nil || delta > maxDuration-s.anchor {
		return Thumbnail{}, false
	}
	return s.SeekMedia(s.anchor + delta)
}

// SeekMedia returns the I-frame covering target on the main timeline.
func (s *Scrubber) SeekMedia(target time.Duration) (Thumbnail, bool) {
	return s.timeline.At(target, s.preferred)
}
