package headtrack

import (
	"math"
	"sync"
	"time"
)

// Config tunes a Smoother. Zero fields take the defaults from DefaultConfig.
type Config struct {
	// TargetDelay is the desired playout lag behind the newest sample.
	TargetDelay time.Duration
	// MinDelay / MaxDelay bound the adaptive playout delay.
	MinDelay time.Duration
	MaxDelay time.Duration
	// MaxExtrapolation caps how long the output may coast on the last
	// estimated velocity after the stream stalls, before it holds still.
	MaxExtrapolation time.Duration
	// SlowTau is the smoothing time constant while the head is still or
	// moving slowly; FastTau applies during genuine fast turns.
	SlowTau time.Duration
	FastTau time.Duration
	// FastTurnRate is the source angular speed (rad/s) that switches the
	// smoother to FastTau. Repeated poses never reach it.
	FastTurnRate float64
	// MaxTrackRate is the slew limit (rad/s) for the rendered pose. It
	// guarantees the output can never teleport after a burst or recovery.
	MaxTrackRate float64
	// PoseEpsilon is the angle (rad) below which two poses are identical.
	PoseEpsilon float64
}

// DefaultConfig returns reasonable values for 60-250 Hz head tracking.
func DefaultConfig() Config {
	return Config{
		TargetDelay:      90 * time.Millisecond,
		MinDelay:         30 * time.Millisecond,
		MaxDelay:         300 * time.Millisecond,
		MaxExtrapolation: 120 * time.Millisecond,
		SlowTau:          120 * time.Millisecond,
		FastTau:          35 * time.Millisecond,
		FastTurnRate:     2.5,
		MaxTrackRate:     8.0,
		PoseEpsilon:      1e-4,
	}
}

func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.TargetDelay <= 0 {
		c.TargetDelay = d.TargetDelay
	}
	if c.MinDelay <= 0 {
		c.MinDelay = d.MinDelay
	}
	if c.MaxDelay <= 0 {
		c.MaxDelay = d.MaxDelay
	}
	if c.MaxExtrapolation <= 0 {
		c.MaxExtrapolation = d.MaxExtrapolation
	}
	if c.SlowTau <= 0 {
		c.SlowTau = d.SlowTau
	}
	if c.FastTau <= 0 {
		c.FastTau = d.FastTau
	}
	if c.FastTurnRate <= 0 {
		c.FastTurnRate = d.FastTurnRate
	}
	if c.MaxTrackRate <= 0 {
		c.MaxTrackRate = d.MaxTrackRate
	}
	if c.PoseEpsilon <= 0 {
		c.PoseEpsilon = d.PoseEpsilon
	}
	if c.TargetDelay < c.MinDelay {
		c.TargetDelay = c.MinDelay
	}
	if c.TargetDelay > c.MaxDelay {
		c.TargetDelay = c.MaxDelay
	}
	return c
}

const (
	maxFrameDelta  = 100 * time.Millisecond
	minVelocityDT  = time.Millisecond
	maxSourceSpeed = 40.0 // rad/s, sanity clamp for corrupt timestamps
	steerGain      = 0.5
	minSteerRate   = 0.8
	maxSteerRate   = 1.25
	delayStep      = 25 * time.Millisecond
	bufferHorizon  = 2 * time.Second
	bufferMaxLen   = 512
)

// Smoother turns a jittery stream of timestamped head poses into a
// continuous orientation for audio rendering. It is safe for concurrent
// use: Add from the network goroutine, PoseAt from the audio callback.
type Smoother struct {
	mu  sync.Mutex
	cfg Config
	buf *sampleBuffer

	playTS     time.Time // cursor on the source timeline
	started    bool
	delay      time.Duration // adaptive playout delay
	out        Pose
	lastRender time.Time
}

func NewSmoother(cfg Config) *Smoother {
	cfg = cfg.withDefaults()
	return &Smoother{
		cfg:   cfg,
		buf:   newSampleBuffer(bufferMaxLen, bufferHorizon),
		delay: cfg.TargetDelay,
	}
}

// Add ingests one sample stamped with the sender's clock. Retransmitted
// and out-of-order packets are absorbed by the jitter buffer.
func (s *Smoother) Add(src time.Time, p Pose) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf.add(src, p)
	if !s.started {
		s.started = true
		s.playTS = src
		s.out = p
	}
}

// PoseAt advances the smoother to the render clock time now and returns
// the pose to spatialize. Call it once per audio block / video frame with
// a monotonic local clock.
func (s *Smoother) PoseAt(now time.Time) Pose {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return Pose{}
	}
	if !s.lastRender.IsZero() {
		dt := now.Sub(s.lastRender)
		if dt < 0 {
			dt = 0
		}
		if dt > maxFrameDelta {
			dt = maxFrameDelta
		}
		s.advance(dt)
	}
	s.lastRender = now
	return s.out
}

// advance integrates the output pose forward by dt of render time.
func (s *Smoother) advance(dt time.Duration) {
	newest, ok := s.buf.newest()
	if !ok {
		return
	}

	// 1. Steer the playout cursor so its depth behind the newest sample
	//    stays near the adaptive delay. The correction is small and
	//    rate-limited, so jitter changes the play rate by at most ±25%
	//    instead of whipping the sound image back and forth.
	depth := newest.at.Sub(s.playTS)
	rate := 1 + steerGain*(float64(depth)-float64(s.delay))/float64(s.delay)
	rate = math.Min(math.Max(rate, minSteerRate), maxSteerRate)
	s.playTS = s.playTS.Add(time.Duration(rate * float64(dt)))

	// 2. Relax the delay back toward the target when the stream is healthy.
	if s.delay > s.cfg.TargetDelay {
		relax := float64(dt) / float64(3*time.Second)
		s.delay -= time.Duration(relax * float64(s.delay-s.cfg.TargetDelay))
	}

	// 3. Resolve the target pose: interpolate inside the buffer, or
	//    extrapolate — bounded — past the newest sample, then hold.
	var target Pose
	if !s.playTS.After(newest.at) {
		target, _ = s.buf.at(s.playTS)
	} else {
		over := s.playTS.Sub(newest.at)
		if over > s.cfg.MaxExtrapolation {
			over = s.cfg.MaxExtrapolation
			s.playTS = newest.at.Add(over) // stop the cursor, hold the pose
			if s.delay < s.cfg.MaxDelay {
				s.delay += delayStep
				if s.delay > s.cfg.MaxDelay {
					s.delay = s.cfg.MaxDelay
				}
			}
		}
		v := s.buf.velocity(s.cfg.PoseEpsilon, minVelocityDT, maxSourceSpeed)
		target = add(newest.pose, scale(v, over.Seconds()))
	}

	// 4. Track the target with a time-stamped spring. A genuine fast turn
	//    (distinct poses, high rate) tightens the constant; repeated poses
	//    report zero velocity and keep the slow, quiet constant.
	vel := s.buf.velocity(s.cfg.PoseEpsilon, minVelocityDT, maxSourceSpeed)
	tau := s.cfg.SlowTau
	if speed(vel) > s.cfg.FastTurnRate {
		tau = s.cfg.FastTau
	}
	alpha := 1 - math.Exp(-float64(dt)/float64(tau))
	step := scale(delta(s.out, target), alpha)

	// 5. Slew limit: the output only ever moves by integration, so a
	//    post-stall burst can be caught up to quickly but never instantly.
	if maxStep := s.cfg.MaxTrackRate * dt.Seconds(); angularDist(Pose{}, step) > maxStep {
		step = scale(step, maxStep/angularDist(Pose{}, step))
	}
	s.out = add(s.out, step)
}
