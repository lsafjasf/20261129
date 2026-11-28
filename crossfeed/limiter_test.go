package crossfeed

import "testing"

func TestLimiterSumCoherenceAndCeiling(t *testing.T) {
	const la = 16
	lim := newPeakLimiter(0.5, 0.05, testSR, la)

	// Drive both channels above the ceiling with different shapes so that an
	// independent per-channel limiter would break the shared-gain property.
	n := 4096
	inL := make([]float64, n)
	inR := make([]float64, n)
	for i := 0; i < n; i++ {
		inL[i] = 1.3
		inR[i] = 0.9
	}

	outL := make([]float64, n)
	outR := make([]float64, n)
	for i := 0; i < n; i++ {
		outL[i], outR[i] = lim.process(inL[i], inR[i])
	}

	for i := la; i < n; i++ {
		if abs64(outL[i]) > 0.5+1e-12 || abs64(outR[i]) > 0.5+1e-12 {
			t.Fatalf("ceiling breach at %d: L=%.6f R=%.6f", i, outL[i], outR[i])
		}
		// Shared gain: the L/R amplitude ratio is preserved exactly.
		wantRatio := inL[i] / inR[i]
		gotRatio := outL[i] / outR[i]
		if d := abs64(gotRatio - wantRatio); d > 1e-12 {
			t.Fatalf("channels scaled by different gain at %d: ratio %v vs %v",
				i, gotRatio, wantRatio)
		}
		// Hence the mono sum is the input sum times one common gain.
		// The leaving sample entered la iterations ago; verify the sum is the
		// entering sum scaled by a single shared multiplier.
		inSum := inL[i-la] + inR[i-la]
		outSum := outL[i] + outR[i]
		commonGain := outSum / inSum
		if d := abs64(outL[i] - commonGain*inL[i-la]); d > 1e-12 {
			t.Fatalf("left not scaled by common gain at %d: %v", i, d)
		}
		if d := abs64(outR[i] - commonGain*inR[i-la]); d > 1e-12 {
			t.Fatalf("sum not scaled by common gain at %d: %v vs %v",
				i, outSum, commonGain*inSum)
		}
	}
}

func TestLimiterDisabledAtFullScale(t *testing.T) {
	lim := newPeakLimiter(1.0, 0.05, testSR, 8)
	if !lim.disabled {
		t.Fatal("limiter should be disabled when ceiling is full scale")
	}
	// First flush the look-ahead delay, then a value must return unchanged.
	for i := 0; i < 8; i++ {
		lim.process(0, 0)
	}
	l, r := lim.process(1.7, -1.7)
	for i := 0; i < 7; i++ {
		lim.process(0, 0)
	}
	l2, r2 := lim.process(0, 0)
	if l2 != 1.7 || r2 != -1.7 {
		t.Fatalf("disabled limiter must pass values through: %v %v", l2, r2)
	}
	_ = l
	_ = r
}

func abs64(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
