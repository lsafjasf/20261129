package hrtfinterp

import "math"

// Synthetic model constants: head radius a, speed of sound c.
const (
	HeadRadius = 0.0875
	SoundSpeed = 343.0
)

// ModelBin describes one frequency bin of the synthetic HRTF table.
type ModelBin struct {
	Frequency float64
}

// DefaultBins contains a low-frequency control bin and a high-frequency bin
// where adjacent grid samples can be more than pi apart in phase.
var DefaultBins = []ModelBin{{Frequency: 1000}, {Frequency: 4000}}

// SyntheticTable builds a small az x el grid using a spherical-head delay and
// head-shadow magnitude model. It is deliberately tiny and fully analytic, so
// every interpolated direction has a known ground-truth spectrum.
func SyntheticTable(azStep, elStep float64, bins []ModelBin) *Table {
	var azimuths []float64
	for az := 0.0; az < 360.0; az += azStep {
		azimuths = append(azimuths, az)
	}
	var elevations []float64
	for el := -90.0; el <= 90.0; el += elStep {
		elevations = append(elevations, el)
	}

	var samples []Sample
	for _, el := range elevations {
		for _, az := range azimuths {
			s := Sample{
				Azimuth:   az,
				Elevation: el,
				L:         make([]complex128, len(bins)),
				R:         make([]complex128, len(bins)),
			}
			for b, bin := range bins {
				s.L[b] = earResponse(az, el, bin.Frequency, true)
				s.R[b] = earResponse(az, el, bin.Frequency, false)
			}
			samples = append(samples, s)
		}
	}
	return NewTable(azimuths, elevations, samples)
}

// EarResponse exposes the analytic ground truth for one ear/direction.
func EarResponse(azimuth, elevation, frequency float64, left bool) complex128 {
	return earResponse(azimuth, elevation, frequency, left)
}

func earResponse(azimuth, elevation, frequency float64, left bool) complex128 {
	az := azimuth * math.Pi / 180
	el := elevation * math.Pi / 180
	earAz := -math.Pi / 2
	if left {
		earAz = math.Pi / 2
	}

	// Path delay: extra travel distance projected onto the ear direction.
	tau := -(HeadRadius / SoundSpeed) * math.Cos(el) * math.Cos(az-earAz)
	phase := -2 * math.Pi * frequency * tau

	// Head-shadow magnitude plus a mild elevation-dependent gain.
	shadow := 1 + 0.25*math.Cos(az-earAz)
	elGain := 1 + 0.1*math.Sin(el)
	mag := shadow * elGain
	return polar(mag, phase)
}
