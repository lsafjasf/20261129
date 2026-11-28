package hrtfinterp

import (
	"math"
	"testing"
)

// asymmetricTable gives L a reversal segment on 0..10 and R a reversal segment
// on 10..20, so the two ears notch at different azimuths.
func asymmetricTable() *Table {
	az := []float64{0, 10, 20}
	el := []float64{0.0}
	goodA := polar(1, 0.2)
	flipA, flipB := polar(1, 1.45), polar(1, -1.45)
	samples := []Sample{
		{Azimuth: 0, Elevation: 0,
			L: []complex128{flipA}, R: []complex128{goodA}},
		{Azimuth: 10, Elevation: 0,
			L: []complex128{flipB}, R: []complex128{flipA}},
		{Azimuth: 20, Elevation: 0,
			L: []complex128{polar(1, -1.0)}, R: []complex128{flipB}},
	}
	return NewTable(az, el, samples)
}

func TestBinauralInconsistencyDetected(t *testing.T) {
	table := asymmetricTable()
	frames := Sweep(table, 0, 0, 20, 0.5, Linear)
	issues := DetectBinauralInconsistency(frames, math.Pi/3, 0.5, 0.6)
	if len(issues) == 0 {
		t.Fatal("expected binaural inconsistencies for complex-linear sweep")
	}

	reasons := map[string]bool{}
	for _, ic := range issues {
		reasons[ic.Reason] = true
	}
	if !reasons["one_ear_phase_reversal"] {
		t.Fatalf("missing one-ear reversal flag, got %v", reasons)
	}
	if !reasons["ipd_jump"] {
		t.Fatalf("missing IPD jump flag, got %v", reasons)
	}
}

func TestBinauralConsistencyForPhasePreserving(t *testing.T) {
	table := asymmetricTable()
	frames := Sweep(table, 0, 0, 20, 1, PhasePreserving)
	issues := DetectBinauralInconsistency(frames, math.Pi/3, 0.5, 0.6)
	if len(issues) != 0 {
		t.Fatalf("phase-preserving sweep should stay consistent, got %v", issues)
	}
}

func TestIPDJumpReflectsAsymmetricReversal(t *testing.T) {
	table := asymmetricTable()
	linear := Sweep(table, 0, 0, 20, 1, Linear)
	safe := Sweep(table, 0, 0, 20, 0.5, PhasePreserving)

	jumpLinear := MaxIPDJump(IPD(linear, 0))
	jumpSafe := MaxIPDJump(IPD(safe, 0))
	if jumpLinear <= jumpSafe {
		t.Fatalf("linear IPD jump %v should exceed phase-preserving %v",
			jumpLinear, jumpSafe)
	}
	if jumpLinear < math.Pi/3 {
		t.Fatalf("linear IPD jump too small: %v", jumpLinear)
	}
}
