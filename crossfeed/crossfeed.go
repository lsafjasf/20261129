// Package crossfeed implements an adjustable headphone crossfeed using only
// the Go standard library.
//
// It addresses two opposite problems:
//
//   - On headphones the two channels are fully isolated, so hard-panned,
//     lateral material sounds unnaturally wide ("inside the head").
//   - Summing to a speaker-style blend naively weakens the phantom centre and
//     makes dialogue sound hollow.
//
// The signal is split into a Mid (coherent/direct) component and a Side
// (lateral) component. Two physically motivated paths are processed
// separately:
//
//   - Direct sound: short inter-aural delay plus a low-pass modelling head
//     shadowing, blended symmetrically between the ears.
//   - Early lateral reflections: a longer, decorrelated (all-pass + delay +
//     low-pass) Side path that adds spaciousness without touching the centre.
//
// Both paths use an energy-conserving symmetric mix, so for every sample
// L_out + R_out == L_in + R_in: the mono sum is bit-for-bit preserved. A
// stereo-linked look-ahead limiter keeps peaks under a configurable ceiling
// while applying identical gain to both channels, which keeps that sum
// coherent.
package crossfeed

import "math"

// Monitor selects the listening chain. Only headphone monitoring applies
// crossfeed; speaker monitoring bypasses the processor untouched (the
// acoustical cross-talk already happens naturally in the room).
type Monitor int

const (
	MonitorHeadphone Monitor = iota
	MonitorSpeaker
)

// Config configures a Processor. Zero value is not usable; call DefaultConfig
// or one of the preset constructors.
type Config struct {
	Monitor Monitor

	// Amount is the direct-sound crossfeed amount in [0,1]. 0 disables
	// crossfeed (raw isolated channels), typical listening values are 0.2-0.4.
	Amount float64

	// ReflectionAmount controls the early lateral reflection path in [0,1].
	// It acts only on the Side component and never affects centre dialogue.
	ReflectionAmount float64

	SampleRate float64

	// DirectDelaySec models the inter-aural time difference for the direct
	// path (~0.3-0.8 ms).
	DirectDelaySec float64
	// DirectCutoffHz models head shadowing on the direct path (~700-2000 Hz).
	DirectCutoffHz float64

	// ReflectionDelaySec is the longer early-reflection arrival (~5-15 ms).
	ReflectionDelaySec float64
	// ReflectionCutoffHz is a darker low-pass for reflections (~500-1000 Hz).
	ReflectionCutoffHz float64
	// AllpassDelaySec decorrelates the reflection to avoid metallic flanging.
	AllpassDelaySec float64

	// Ceiling is the limiter ceiling in linear amplitude, e.g. 0.95
	// (~ -0.45 dBFS). Use 1.0 to allow full scale.
	Ceiling float64
	// LookAheadSec is the limiter look-ahead (e.g. 1 ms).
	LookAheadSec float64
	// ReleaseSec is the limiter release time (e.g. 0.1 s).
	ReleaseSec float64
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func delaySamples(sec, rate float64) int {
	n := int(math.Round(sec * rate))
	if n < 1 {
		n = 1
	}
	return n
}

// DefaultConfig returns a conservative, natural-sounding starting point.
func DefaultConfig(sampleRate float64) Config {
	return Config{
		Monitor:            MonitorHeadphone,
		Amount:             0.3,
		ReflectionAmount:   0.25,
		SampleRate:         sampleRate,
		DirectDelaySec:     0.0006,
		DirectCutoffHz:     1200,
		ReflectionDelaySec: 0.010,
		ReflectionCutoffHz: 700,
		AllpassDelaySec:    0.003,
		Ceiling:            0.95,
		LookAheadSec:       0.001,
		ReleaseSec:         0.1,
	}
}

// PresetOff disables crossfeed (raw channel isolation).
func PresetOff(sampleRate float64) Config {
	c := DefaultConfig(sampleRate)
	c.Amount = 0
	c.ReflectionAmount = 0
	return c
}

// PresetMild is a subtle correction for comfortable headphone listening.
func PresetMild(sampleRate float64) Config {
	c := DefaultConfig(sampleRate)
	c.Amount = 0.2
	c.ReflectionAmount = 0.15
	return c
}

// PresetSpeakerLike approximates loudspeaker cross-talk for headphones.
func PresetSpeakerLike(sampleRate float64) Config {
	c := DefaultConfig(sampleRate)
	c.Amount = 0.45
	c.ReflectionAmount = 0.35
	c.DirectDelaySec = 0.0007
	c.DirectCutoffHz = 900
	return c
}
