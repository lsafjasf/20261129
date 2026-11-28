package hrtfinterp

import (
	"math"
	"math/cmplx"
)

// Frame is one interpolated HRTF direction during a head-turn sweep.
type Frame struct {
	Azimuth float64
	L, R    []complex128
}

// ReversalEvent marks a ~pi phase flip between two consecutive frames.
type ReversalEvent struct {
	FrameIndex int
	Azimuth    float64
	Ear        string
	Bin        int
	Jump       float64
	Magnitude  float64
}

// Inconsistency flags a direction where the two ears disagree.
type Inconsistency struct {
	FrameIndex int
	Azimuth    float64
	Bin        int
	Reason     string
	Detail     float64
}

// Sweep interpolates a sequence of directions at fixed elevation.
func Sweep(t *Table, elevation, startAz, endAz, step float64, m Method) []Frame {
	var frames []Frame
	for az := startAz; az <= endAz+1e-9; az += step {
		n := t.Neighborhood(az, elevation)
		l, r := n.Interpolate(m)
		frames = append(frames, Frame{Azimuth: az, L: l, R: r})
	}
	return frames
}

// DetectReversals scans each ear/bin for a complex-linear phase reversal.
//
// The reversal is a chord crossing through the origin, so its signature is the
// conjunction of (1) a local magnitude minimum whose value is below dipFrac
// times the larger neighbor magnitude and (2) a wrapped phase change above
// phaseJump radians accumulated across the notch window. A coarse or fine
// sweep splits the pi flip into many small jumps, so a windowed cumulative
// phase change is used instead of a single frame-to-frame delta.
func DetectReversals(frames []Frame, phaseJump, dipFrac float64) []ReversalEvent {
	var events []ReversalEvent
	if len(frames) < 2 {
		return events
	}
	bins := len(frames[0].L)
	window := 4
	for b := 0; b < bins; b++ {
		for _, ear := range []string{"L", "R"} {
			for i := 0; i < len(frames); i++ {
				cur := earValue(frames[i], ear, b)
				mag := cmplx.Abs(cur)
				if !isLocalMin(frames, i, ear, b) || !deepEnough(frames, i, ear, b, mag, dipFrac) {
					continue
				}
				jump := windowedPhaseJump(frames, i, ear, b, window)
				if jump <= phaseJump {
					continue
				}
				events = append(events, ReversalEvent{
					FrameIndex: i,
					Azimuth:    frames[i].Azimuth,
					Ear:        ear,
					Bin:        b,
					Jump:       jump,
					Magnitude:  mag,
				})
			}
		}
	}
	return events
}

func earValue(f Frame, ear string, bin int) complex128 {
	if ear == "R" {
		return f.R[bin]
	}
	return f.L[bin]
}

func isLocalMin(frames []Frame, i int, ear string, bin int) bool {
	mag := cmplx.Abs(earValue(frames[i], ear, bin))
	leftOK, rightOK := true, true
	if i > 0 {
		left := cmplx.Abs(earValue(frames[i-1], ear, bin))
		leftOK = mag <= left || nearlyEqual(mag, left)
	}
	if i < len(frames)-1 {
		right := cmplx.Abs(earValue(frames[i+1], ear, bin))
		rightOK = mag <= right || nearlyEqual(mag, right)
	}
	return leftOK && rightOK
}

func deepEnough(frames []Frame, i int, ear string, bin int, mag, dipFrac float64) bool {
	ref := notchReferenceMagnitude(frames, i, ear, bin, 4)
	if ref == 0 {
		return mag == 0
	}
	return mag/ref < dipFrac
}

// notchReferenceMagnitude takes the larger magnitude at the edges of the
// window, representing the healthy spectral level outside the notch.
func notchReferenceMagnitude(frames []Frame, i int, ear string, bin, window int) float64 {
	left, right := i, i
	if i-window >= 0 {
		left = i - window
	}
	if i+window <= len(frames)-1 {
		right = i + window
	}
	mLeft := cmplx.Abs(earValue(frames[left], ear, bin))
	mRight := cmplx.Abs(earValue(frames[right], ear, bin))
	if mRight > mLeft {
		return mRight
	}
	return mLeft
}

// windowedPhaseJump sums wrapped phase deltas over a symmetric window around
// the notch center. Individual deltas stay small on a fine sweep, but their
// sum across a phase reversal approaches pi.
func windowedPhaseJump(frames []Frame, i int, ear string, bin, window int) float64 {
	lo := i - window
	if lo < 1 {
		lo = 1
	}
	hi := i + window
	if hi > len(frames)-1 {
		hi = len(frames) - 1
	}
	var total float64
	for k := lo; k <= hi; k++ {
		d := WrapPi(cmplx.Phase(earValue(frames[k], ear, bin)) -
			cmplx.Phase(earValue(frames[k-1], ear, bin)))
		total += d
	}
	return math.Abs(total)
}

// IPDPoint is the wrapped interaural phase difference at one direction.
type IPDPoint struct {
	Azimuth    float64
	IPD        float64
	LMagnitude float64
	RMagnitude float64
}

// IPD returns wrapped IPD (phase(L) - phase(R)) for one frequency bin.
func IPD(frames []Frame, bin int) []IPDPoint {
	points := make([]IPDPoint, len(frames))
	for i, f := range frames {
		points[i] = IPDPoint{
			Azimuth:    f.Azimuth,
			IPD:        WrapPi(cmplx.Phase(f.L[bin]) - cmplx.Phase(f.R[bin])),
			LMagnitude: cmplx.Abs(f.L[bin]),
			RMagnitude: cmplx.Abs(f.R[bin]),
		}
	}
	return points
}

// MaxIPDJump returns the largest frame-to-frame wrapped IPD change.
func MaxIPDJump(points []IPDPoint) float64 {
	var maxJump float64
	for i := 1; i < len(points); i++ {
		jump := math.Abs(WrapPi(points[i].IPD - points[i-1].IPD))
		if jump > maxJump {
			maxJump = jump
		}
	}
	return maxJump
}

// DetectBinauralInconsistency combines two signals of binaural disagreement:
// a phase reversal in only one ear, or an IPD jump exceeding ipdThreshold.
func DetectBinauralInconsistency(frames []Frame, phaseJump, dipFrac, ipdThreshold float64) []Inconsistency {
	reversals := DetectReversals(frames, phaseJump, dipFrac)
	type key struct{ i, b int }
	lEars := map[key]bool{}
	rEars := map[key]bool{}
	for _, ev := range reversals {
		k := key{ev.FrameIndex, ev.Bin}
		if ev.Ear == "L" {
			lEars[k] = true
		} else {
			rEars[k] = true
		}
	}

	var out []Inconsistency
	seen := map[key]string{}
	for k := range lEars {
		if !rEars[k] {
			seen[k] = "one_ear_phase_reversal"
		}
	}
	for k := range rEars {
		if !lEars[k] {
			seen[k] = "one_ear_phase_reversal"
		}
	}
	for k, reason := range seen {
		out = append(out, Inconsistency{
			FrameIndex: k.i,
			Azimuth:    frames[k.i].Azimuth,
			Bin:        k.b,
			Reason:     reason,
			Detail:     phaseJump,
		})
	}

	bins := len(frames[0].L)
	for b := 0; b < bins; b++ {
		points := IPD(frames, b)
		for i := 1; i < len(points); i++ {
			jump := math.Abs(WrapPi(points[i].IPD - points[i-1].IPD))
			if jump > ipdThreshold {
				out = append(out, Inconsistency{
					FrameIndex: i,
					Azimuth:    frames[i].Azimuth,
					Bin:        b,
					Reason:     "ipd_jump",
					Detail:     jump,
				})
			}
		}
	}
	return out
}

func WrapPi(a float64) float64 {
	for a > math.Pi {
		a -= 2 * math.Pi
	}
	for a <= -math.Pi {
		a += 2 * math.Pi
	}
	return a
}
