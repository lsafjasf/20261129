package crossfeed

import "math"

// peakLimiter is a stereo-linked look-ahead brickwall limiter.
//
// A single gain is derived from the larger of the two channel levels, so the
// same multiplier is always applied to L and R: g*L + g*R == g*(L+R). The
// mono sum is therefore only scaled, never altered in shape.
//
// Attack is instantaneous (any overshoot inside the look-ahead window is
// caught before it reaches the output), while release is smoothed to avoid
// pumping. The fixed latency equals lookAheadSamples.
type peakLimiter struct {
	disabled  bool
	ceiling   float64
	releaseK  float64
	lookahead int

	gain    float64
	levels  []float64
	levelAt int
	left    ringDelay
	right   ringDelay
}

func newPeakLimiter(ceiling float64, releaseTimeSec, sampleRate float64, lookAheadSamples int) peakLimiter {
	if ceiling <= 0 || ceiling > 1 {
		ceiling = 1
	}
	if lookAheadSamples < 1 {
		lookAheadSamples = 1
	}
	disabled := ceiling == 1
	releaseK := math.Exp(-1 / (releaseTimeSec * sampleRate))
	return peakLimiter{
		disabled:  disabled,
		ceiling:   ceiling,
		releaseK:  releaseK,
		lookahead: lookAheadSamples,
		gain:      1,
		levels:    make([]float64, lookAheadSamples+1),
		left:      newRingDelay(lookAheadSamples),
		right:     newRingDelay(lookAheadSamples),
	}
}

// latency returns the introduced delay in samples.
func (l *peakLimiter) latency() int { return l.lookahead }

func (l *peakLimiter) reset() {
	l.gain = 1
	for i := range l.levels {
		l.levels[i] = 0
	}
	l.levelAt = 0
	l.left.reset()
	l.right.reset()
}

// process limits one stereo sample. The output is delayed by lookahead samples;
// until the delay fills, zeros are emitted (handled by the ring buffers).
func (l *peakLimiter) process(inL, inR float64) (float64, float64) {
	if l.disabled {
		// Keep the look-ahead delay semantics consistent by still routing
		// through the buffers, but never apply gain.
		return l.left.process(inL), l.right.process(inR)
	}
	l.levels[l.levelAt] = math.Max(math.Abs(inL), math.Abs(inR))
	l.levelAt = (l.levelAt + 1) % len(l.levels)

	// Worst-case level that the currently leaving sample will see across the
	// whole window it belongs to.
	peak := 0.0
	for _, v := range l.levels {
		if v > peak {
			peak = v
		}
	}

	target := 1.0
	if peak > l.ceiling {
		target = l.ceiling / peak
	}
	// Instant attack, smoothed release.
	if target < l.gain {
		l.gain = target
	} else {
		l.gain = target + l.releaseK*(l.gain-target)
		// Snap back to exact unity once effectively released, so an inactive
		// limiter is bit-for-bit transparent.
		if target == 1 && l.gain > 1-1e-9 {
			l.gain = 1
		}
	}

	outL := l.left.process(inL) * l.gain
	outR := l.right.process(inR) * l.gain
	return outL, outR
}
