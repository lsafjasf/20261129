// Package clearkey provides offline ClearKey license validation and cache
// access built around a trusted, non-decreasing time source.
package clearkey

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrInvalidClock reports an unusable clock sample or checkpoint.
var ErrInvalidClock = errors.New("clearkey: invalid clock")

// ClockState describes the health of the wall clock relative to the trusted
// monotonic timeline.
type ClockState uint8

const (
	ClockOK ClockState = iota
	ClockWallRollback
	ClockMonotonicReset
)

func (s ClockState) String() string {
	switch s {
	case ClockOK:
		return "ok"
	case ClockWallRollback:
		return "wall_rollback"
	case ClockMonotonicReset:
		return "monotonic_reset"
	default:
		return "unknown"
	}
}

// ClockAnomaly reports whether the reading contains evidence of a broken local
// clock. It is deliberately independent from license validity: an anomalous
// clock can still be inside a valid license, but it must never extend one.
func (s ClockState) ClockAnomaly() bool {
	return s == ClockWallRollback || s == ClockMonotonicReset
}

// MonotonicSample couples one wall-clock observation with a monotonic reading.
// Elapsed must be measured from a fixed origin that does not move backwards
// while the process is alive.
type MonotonicSample struct {
	Wall    time.Time
	Elapsed time.Duration
}

// MonotonicSampler is implemented by the system clock and by deterministic
// test clocks.
type MonotonicSampler interface {
	Sample() MonotonicSample
}

// SystemMonotonicSampler uses time.Now's monotonic component.
type SystemMonotonicSampler struct {
	origin time.Time
}

// NewSystemMonotonicSampler creates a sampler anchored at the current instant.
func NewSystemMonotonicSampler() *SystemMonotonicSampler {
	return &SystemMonotonicSampler{origin: time.Now()}
}

// Sample returns the current wall time and monotonic elapsed time.
func (s *SystemMonotonicSampler) Sample() MonotonicSample {
	now := time.Now()
	return MonotonicSample{
		Wall:    now.Round(0),
		Elapsed: now.Sub(s.origin),
	}
}

// ClockReading is the result of a trusted clock observation. Effective is the
// only timestamp that license checks may use.
type ClockReading struct {
	Wall      time.Time
	Effective time.Time
	Elapsed   time.Duration
	Drift     time.Duration
	State     ClockState
}

// Anomalous reports whether this reading is affected by a clock problem.
func (r ClockReading) Anomalous() bool {
	return r.State.ClockAnomaly()
}

// Clock supplies trusted readings. Implementations must never return an
// Effective value earlier than a previously returned Effective value.
type Clock interface {
	Now() ClockReading
}

// ClockOptions tunes anomaly detection. The effective timeline is protected
// regardless of these values; options only affect classification.
type ClockOptions struct {
	// BackwardTolerance is the wall-clock regression treated as a normal
	// adjustment. Effective time still never moves backwards.
	BackwardTolerance time.Duration
}

// ClockCheckpoint persists the trusted lower bound across process restarts.
type ClockCheckpoint struct {
	Version int       `json:"version"`
	Trusted time.Time `json:"trusted"`
	Wall    time.Time `json:"wall"`
	SavedAt time.Time `json:"saved_at"`
}

// ClockCheckpointVersion is the on-disk format version.
const ClockCheckpointVersion = 1

// CheckpointStore is a minimal persistence boundary for ClockCheckpoint.
// Implementations must write atomically because a lost newer checkpoint
// weakens rollback protection after restart.
type CheckpointStore interface {
	LoadClock() (ClockCheckpoint, error)
	SaveClock(ClockCheckpoint) error
}

// MonotonicClock turns wall-clock readings into a non-decreasing trusted
// timeline. A checkpoint can be supplied after a restart so that moving the
// device clock backwards cannot revive an expired license.
type MonotonicClock struct {
	mu sync.Mutex

	sampler  MonotonicSampler
	options  ClockOptions
	trusted  time.Time
	lastWall time.Time
	lastMono time.Duration
	started  bool
	last     ClockReading
}

// NewMonotonicClock creates a clock from its first valid sample.
func NewMonotonicClock(sampler MonotonicSampler) (*MonotonicClock, error) {
	return NewMonotonicClockWithOptions(sampler, ClockOptions{})
}

// NewMonotonicClockWithOptions creates a clock with explicit anomaly
// tolerances.
func NewMonotonicClockWithOptions(sampler MonotonicSampler, options ClockOptions) (*MonotonicClock, error) {
	if sampler == nil {
		return nil, fmt.Errorf("%w: nil sampler", ErrInvalidClock)
	}
	if options.BackwardTolerance < 0 {
		return nil, fmt.Errorf("%w: negative backward tolerance", ErrInvalidClock)
	}
	c := &MonotonicClock{sampler: sampler, options: options}
	sample := sampler.Sample()
	if err := validateSample(sample); err != nil {
		return nil, err
	}
	c.started = true
	c.trusted = sample.Wall
	c.lastWall = sample.Wall
	c.lastMono = sample.Elapsed
	return c, nil
}

// Restore establishes a trusted checkpoint. The next Now call uses the
// checkpoint as a floor, so a wall clock before it is classified as rollback.
func (c *MonotonicClock) Restore(checkpoint ClockCheckpoint) error {
	if c == nil {
		return fmt.Errorf("%w: nil clock", ErrInvalidClock)
	}
	if checkpoint.Version != ClockCheckpointVersion {
		return fmt.Errorf("%w: unsupported checkpoint version %d", ErrInvalidClock, checkpoint.Version)
	}
	if checkpoint.Trusted.IsZero() || checkpoint.Wall.IsZero() {
		return fmt.Errorf("%w: incomplete checkpoint", ErrInvalidClock)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	sample := c.sampler.Sample()
	if err := validateSample(sample); err != nil {
		return err
	}
	wallAtSave := checkpoint.Wall
	if checkpoint.SavedAt.After(wallAtSave) {
		wallAtSave = checkpoint.SavedAt
	}
	c.started = true
	if checkpoint.Trusted.After(c.trusted) {
		c.trusted = checkpoint.Trusted
		c.lastWall = wallAtSave
	} else {
		c.lastWall = sample.Wall
	}
	c.lastMono = sample.Elapsed
	c.last = ClockReading{}
	return nil
}

// Now returns a trusted reading. Effective never decreases, even if the wall
// clock jumps backwards or the monotonic source resets.
func (c *MonotonicClock) Now() ClockReading {
	c.mu.Lock()
	defer c.mu.Unlock()

	sample := c.sampler.Sample()
	return c.observeLocked(sample)
}

func (c *MonotonicClock) observeLocked(sample MonotonicSample) ClockReading {
	if err := validateSample(sample); err != nil {
		return ClockReading{State: ClockMonotonicReset}
	}
	if !c.started {
		c.started = true
		c.trusted = sample.Wall
		c.lastWall = sample.Wall
		c.lastMono = sample.Elapsed
		c.last = ClockReading{
			Wall:      sample.Wall,
			Effective: sample.Wall,
			Elapsed:   sample.Elapsed,
		}
		return c.last
	}

	delta := sample.Elapsed - c.lastMono
	state := ClockOK
	if delta < 0 {
		delta = 0
		state = ClockMonotonicReset
	}

	monotonicFloor := c.trusted.Add(delta)
	if sample.Wall.Before(c.lastWall) &&
		c.lastWall.Sub(sample.Wall) > c.options.BackwardTolerance &&
		state == ClockOK {
		state = ClockWallRollback
	}
	if sample.Wall.Before(monotonicFloor) && state == ClockOK {
		state = ClockWallRollback
	}

	effective := monotonicFloor
	if sample.Wall.After(effective) {
		effective = sample.Wall
	}
	if effective.Before(c.trusted) {
		effective = c.trusted
	}

	reading := ClockReading{
		Wall:      sample.Wall,
		Effective: effective,
		Elapsed:   sample.Elapsed,
		Drift:     effective.Sub(sample.Wall),
		State:     state,
	}
	c.trusted = effective
	c.lastWall = sample.Wall
	c.lastMono = sample.Elapsed
	c.last = reading
	return reading
}

// Checkpoint returns the latest trusted lower bound for persistence. Store the
// result atomically; losing a newer checkpoint weakens rollback protection.
func (c *MonotonicClock) Checkpoint() ClockCheckpoint {
	if c == nil {
		return ClockCheckpoint{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	reading := c.observeLocked(c.sampler.Sample())
	return ClockCheckpoint{
		Version: ClockCheckpointVersion,
		Trusted: c.trusted,
		Wall:    reading.Wall,
		SavedAt: reading.Effective,
	}
}

// SaveCheckpoint persists the current trusted lower bound.
func (c *MonotonicClock) SaveCheckpoint(store CheckpointStore) error {
	if c == nil || store == nil {
		return fmt.Errorf("%w: nil checkpoint store", ErrInvalidClock)
	}
	checkpoint := c.Checkpoint()
	if err := store.SaveClock(checkpoint); err != nil {
		return fmt.Errorf("clearkey: save clock checkpoint: %w", err)
	}
	return nil
}

// OpenMonotonicClock restores a persisted checkpoint when one exists and
// returns whether a checkpoint was loaded.
func OpenMonotonicClock(sampler MonotonicSampler, store CheckpointStore, options ClockOptions) (*MonotonicClock, bool, error) {
	if store == nil {
		return nil, false, fmt.Errorf("%w: nil checkpoint store", ErrInvalidClock)
	}
	clock, err := NewMonotonicClockWithOptions(sampler, options)
	if err != nil {
		return nil, false, err
	}
	checkpoint, err := store.LoadClock()
	if err != nil {
		return nil, false, fmt.Errorf("clearkey: load clock checkpoint: %w", err)
	}
	if checkpoint == (ClockCheckpoint{}) {
		return clock, false, nil
	}
	if err := clock.Restore(checkpoint); err != nil {
		return nil, false, err
	}
	return clock, true, nil
}

func validateSample(sample MonotonicSample) error {
	if sample.Wall.IsZero() {
		return fmt.Errorf("%w: zero wall time", ErrInvalidClock)
	}
	if sample.Elapsed < 0 {
		return fmt.Errorf("%w: negative monotonic elapsed", ErrInvalidClock)
	}
	return nil
}

// ManualClock is a deterministic Clock for tests and for integration with an
// existing player loop.
type ManualClock struct {
	mu      sync.Mutex
	reading ClockReading
}

// NewManualClock creates a healthy manual clock.
func NewManualClock(wall time.Time) *ManualClock {
	return &ManualClock{reading: ClockReading{
		Wall:      wall,
		Effective: wall,
		State:     ClockOK,
	}}
}

// Set replaces the current reading.
func (c *ManualClock) Set(reading ClockReading) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reading = reading
}

// Advance moves wall and effective time forward together.
func (c *ManualClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reading.Wall = c.reading.Wall.Add(delta)
	c.reading.Effective = c.reading.Effective.Add(delta)
	c.reading.Elapsed += delta
	c.reading.Drift = 0
	c.reading.State = ClockOK
}

// Now returns a copy of the current reading.
func (c *ManualClock) Now() ClockReading {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reading
}
