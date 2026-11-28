package acoustics

import (
	"math"
	"testing"
)

func TestDistancePressureGainIsInverseDistance(t *testing.T) {
	if got := DistancePressureGain(1, 1); math.Abs(got-1) > 1e-12 {
		t.Fatalf("gain at reference distance = %v, want 1", got)
	}
	if got := DistancePressureGain(10, 1); math.Abs(got-0.1) > 1e-12 {
		t.Fatalf("gain at 10 m = %v, want 0.1", got)
	}
	if got := DistancePressureGain(1000, 1); math.Abs(got-0.001) > 1e-12 {
		t.Fatalf("gain at 1 km = %v, want 0.001", got)
	}
}

func TestDistanceAttenuationIsTwentyLogTen(t *testing.T) {
	if got := DistanceAttenuationDB(10, 1); math.Abs(got+20) > 1e-12 {
		t.Fatalf("attenuation at 10 m = %v dB, want -20 dB", got)
	}
}

func TestDistanceGainClampsNearField(t *testing.T) {
	if got := DistancePressureGain(0, 1); got != 1 {
		t.Fatalf("gain at zero distance = %v, want clamped 1", got)
	}
	if got := DistancePressureGain(0, 0); got != 0 {
		t.Fatalf("gain with zero reference = %v, want 0", got)
	}
}
