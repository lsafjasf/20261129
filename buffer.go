package headtrack

import (
	"sort"
	"time"
)

type sample struct {
	at   time.Time
	pose Pose
}

// sampleBuffer is a timestamp-ordered window of head poses.
// It is the receiver-side jitter buffer: samples are indexed by the
// sender's timestamps, never by their arrival times.
type sampleBuffer struct {
	samples []sample
	maxLen  int
	horizon time.Duration
}

func newSampleBuffer(maxLen int, horizon time.Duration) *sampleBuffer {
	return &sampleBuffer{maxLen: maxLen, horizon: horizon}
}

// add inserts a sample in timestamp order. A sample whose timestamp is
// already present is a retransmission and is dropped, so duplicated
// packets can never fabricate motion.
func (b *sampleBuffer) add(at time.Time, p Pose) {
	n := len(b.samples)
	i := sort.Search(n, func(i int) bool { return !b.samples[i].at.Before(at) })
	if i < n && b.samples[i].at.Equal(at) {
		return
	}
	b.samples = append(b.samples, sample{})
	copy(b.samples[i+1:], b.samples[i:])
	b.samples[i] = sample{at: at, pose: p}
	b.prune()
}

func (b *sampleBuffer) prune() {
	if n := len(b.samples); n > 0 {
		cutoff := b.samples[n-1].at.Add(-b.horizon)
		first := sort.Search(n, func(i int) bool { return !b.samples[i].at.Before(cutoff) })
		if first > 0 {
			b.samples = append([]sample(nil), b.samples[first:]...)
		}
	}
	if len(b.samples) > b.maxLen {
		b.samples = append([]sample(nil), b.samples[len(b.samples)-b.maxLen:]...)
	}
}

func (b *sampleBuffer) newest() (sample, bool) {
	if len(b.samples) == 0 {
		return sample{}, false
	}
	return b.samples[len(b.samples)-1], true
}

// at returns the interpolated pose on the source timeline. Timestamps
// outside the buffered range clamp to the nearest endpoint.
func (b *sampleBuffer) at(t time.Time) (Pose, bool) {
	n := len(b.samples)
	if n == 0 {
		return Pose{}, false
	}
	if !t.After(b.samples[0].at) {
		return b.samples[0].pose, true
	}
	if !t.Before(b.samples[n-1].at) {
		return b.samples[n-1].pose, true
	}
	i := sort.Search(n, func(i int) bool { return b.samples[i].at.After(t) })
	lo, hi := b.samples[i-1], b.samples[i]
	span := hi.at.Sub(lo.at)
	if span <= 0 {
		return hi.pose, true
	}
	frac := float64(t.Sub(lo.at)) / float64(span)
	return lerp(lo.pose, hi.pose, frac), true
}

// velocity estimates angular velocity (rad/s per axis) from the two most
// recent *distinct* poses. Runs of repeated poses — a still head, or a
// sensor re-sending an unchanged frame — yield zero velocity, while a
// genuine fast turn keeps its true rate.
func (b *sampleBuffer) velocity(eps float64, minDT time.Duration, maxSpeed float64) Pose {
	n := len(b.samples)
	if n < 2 {
		return Pose{}
	}
	last := b.samples[n-1]
	for i := n - 2; i >= 0; i-- {
		prev := b.samples[i]
		if almostEqual(prev.pose, last.pose, eps) {
			continue
		}
		dt := last.at.Sub(prev.at)
		if dt < minDT {
			dt = minDT
		}
		v := scale(delta(prev.pose, last.pose), 1/dt.Seconds())
		if s := speed(v); s > maxSpeed {
			v = scale(v, maxSpeed/s)
		}
		return v
	}
	return Pose{}
}
