package hrtfinterp

import (
	"math"
	"math/cmplx"
	"testing"
)

// reversalTable places two nearly antipodal complex anchors at azimuth 0 and
// 10. Their magnitudes are equal, so the complex chord crosses close to zero.
func reversalTable() *Table {
	az := []float64{0, 10}
	el := []float64{0.0}
	anchorA := polar(1, 1.45)
	anchorB := polar(1, -1.45)
	samples := []Sample{
		sampleAt(0, 0, anchorA, anchorA),
		sampleAt(10, 0, anchorB, anchorB),
	}
	return NewTable(az, el, samples)
}

func TestLinearInterpolationReversesPhase(t *testing.T) {
	table := reversalTable()
	n := table.Neighborhood(5, 0)
	l, _ := n.Interpolate(Linear)

	if cmplx.Abs(l[0]) > 0.15 {
		t.Fatalf("expected magnitude notch near zero, got |H|=%v", cmplx.Abs(l[0]))
	}

	nBefore := table.Neighborhood(4, 0)
	nAfter := table.Neighborhood(6, 0)
	before, _ := nBefore.Interpolate(Linear)
	after, _ := nAfter.Interpolate(Linear)
	jump := math.Abs(WrapPi(cmplx.Phase(after[0]) - cmplx.Phase(before[0])))
	if jump < math.Pi/2 {
		t.Fatalf("expected ~pi phase reversal across notch, jump=%v", jump)
	}
}

func TestPhasePreservingDoesNotReverse(t *testing.T) {
	table := reversalTable()
	var phases []float64
	var minMag = math.Inf(1)
	for az := 0.0; az <= 10.0; az += 1 {
		l, _ := table.Neighborhood(az, 0).Interpolate(PhasePreserving)
		phases = append(phases, cmplx.Phase(l[0]))
		if mag := cmplx.Abs(l[0]); mag < minMag {
			minMag = mag
		}
	}

	if minMag < 0.9 {
		t.Fatalf("phase-preserving path must not notch through zero, min |H|=%v", minMag)
	}
	for i := 1; i < len(phases); i++ {
		jump := math.Abs(WrapPi(phases[i] - phases[i-1]))
		if jump > math.Pi/4 {
			t.Fatalf("unexpected phase jump %v at step %d; phases=%v", jump, i, phases)
		}
	}

	end, _ := table.Neighborhood(10, 0).Interpolate(PhasePreserving)
	want := polar(1, -1.45)
	if math.Abs(cmplx.Phase(end[0])-cmplx.Phase(want)) > eps {
		t.Fatalf("anchor phase not preserved: got %v want %v", end[0], want)
	}
}

func TestMagnitudeInterpolationDropsPhase(t *testing.T) {
	table := reversalTable()
	mid, _ := table.Neighborhood(5, 0).Interpolate(Magnitude)
	if imag(mid[0]) != 0 || real(mid[0]) != 1 {
		t.Fatalf("expected zero-phase magnitude 1, got %v", mid[0])
	}

	frames := Sweep(table, 0, 0, 10, 1, Magnitude)
	events := DetectReversals(frames, math.Pi/3, 0.5)
	if len(events) != 0 {
		t.Fatalf("magnitude-only interpolation cannot phase-reverse, events=%v", events)
	}
}

func TestDetectReversalsLinearOnly(t *testing.T) {
	table := reversalTable()
	for _, tc := range []struct {
		method Method
		want   int
	}{
		{Linear, 2},
		{PhasePreserving, 0},
		{Magnitude, 0},
	} {
		frames := Sweep(table, 0, 0, 10, 0.5, tc.method)
		events := DetectReversals(frames, math.Pi/3, 0.5)
		if len(events) != tc.want {
			t.Fatalf("method %d: got %d reversal events, want %d (%v)",
				tc.method, len(events), tc.want, events)
		}
	}
}
