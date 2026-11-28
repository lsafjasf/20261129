package hrtfinterp

import (
	"math"
	"math/cmplx"
)

// Method selects how complex HRTF spectra are interpolated between samples.
type Method int

const (
	// Linear interpolates the complex values directly. When two anchors point
	// in nearly opposite directions the chord passes near zero and the phase
	// flips by ~pi: the source of the fast head-turn phase reversal artifact.
	Linear Method = iota
	// PhasePreserving interpolates unwrapped phase and magnitude separately,
	// so phase moves monotonically between anchors instead of jumping.
	PhasePreserving
	// Magnitude interpolates magnitude only and drops the phase entirely.
	// It never phase-reverses, but destroys interaural phase differences.
	Magnitude
)

// Interpolate evaluates both ears at the direction carried by n.
func (n Neighborhood) Interpolate(method Method) (L, R []complex128) {
	bins := len(n.LoElLoAz.L)
	L = make([]complex128, bins)
	R = make([]complex128, bins)
	for b := 0; b < bins; b++ {
		L[b] = n.interpEar(true, b, method)
		R[b] = n.interpEar(false, b, method)
	}
	return L, R
}

func (n Neighborhood) interpEar(left bool, bin int, method Method) complex128 {
	lo := mix(n.LoElLoAz, n.HiElLoAz, left, bin, n.ElFrac, method)
	hi := mix(n.LoElHiAz, n.HiElHiAz, left, bin, n.ElFrac, method)
	return blend(lo, hi, n.AzFrac, method)
}

func mix(a, b Sample, left bool, bin int, f float64, m Method) complex128 {
	av, bv := a.L[bin], b.L[bin]
	if !left {
		av, bv = a.R[bin], b.R[bin]
	}
	return blend(av, bv, f, m)
}

func blend(a, b complex128, f float64, m Method) complex128 {
	switch m {
	case Linear:
		return a*complex(1-f, 0) + b*complex(f, 0)
	case PhasePreserving:
		return polar(lerp(cmplx.Abs(a), cmplx.Abs(b), f),
			lerp(cmplx.Phase(a), unwrapPhase(cmplx.Phase(a), cmplx.Phase(b)), f))
	case Magnitude:
		return complex(lerp(cmplx.Abs(a), cmplx.Abs(b), f), 0)
	default:
		panic("unknown interpolation method")
	}
}

func unwrapPhase(phiA, phiB float64) float64 {
	for phiB-phiA > math.Pi {
		phiB -= 2 * math.Pi
	}
	for phiB-phiA < -math.Pi {
		phiB += 2 * math.Pi
	}
	return phiB
}

func lerp(a, b, f float64) float64 { return a + (b-a)*f }

func polar(mag, phase float64) complex128 {
	return complex(mag*math.Cos(phase), mag*math.Sin(phase))
}
