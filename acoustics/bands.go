package acoustics

import (
	"fmt"
	"math"
)

// DefaultBandCentersHz are octave-band centers from 63 Hz through 16 kHz.
// The upper bands are included because air absorption is most visible there.
var defaultBandCentersHz = []float64{
	63, 125, 250, 500, 1000, 2000, 4000, 8000, 16000,
}

// DefaultBandCenters returns a copy of the default octave-band centers.
func DefaultBandCenters() []float64 {
	return append([]float64(nil), defaultBandCentersHz...)
}

func validateBandCenters(bands []float64) ([]float64, error) {
	if len(bands) == 0 {
		return DefaultBandCenters(), nil
	}
	for i, hz := range bands {
		if math.IsNaN(hz) || math.IsInf(hz, 0) || hz <= 0 {
			return nil, fmt.Errorf("band %d has invalid frequency %v Hz", i, hz)
		}
	}
	return append([]float64(nil), bands...), nil
}
