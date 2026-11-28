package crossfeed

import (
	"math"
	"testing"
)

const testSR = 48000.0

func stereoNoise(n int, seed float64) ([]float64, []float64) {
	l := make([]float64, n)
	r := make([]float64, n)
	for i := range l {
		l[i] = 0.8 * math.Sin(2*math.Pi*(200+seed)*float64(i)/testSR)
		r[i] = 0.7 * math.Sin(2*math.Pi*(630+seed)*float64(i)/testSR+1.3)
	}
	return l, r
}

func TestMonoSumPreserved(t *testing.T) {
	for _, amount := range []float64{0, 0.1, 0.3, 0.7, 1} {
		cfg := PresetSpeakerLike(testSR)
		cfg.Amount = amount
		cfg.ReflectionAmount = amount
		// Keep the safety limiter inactive so this isolates the crossfeed
		// stage; limiter scaling is covered by TestPeakCeiling.
		cfg.Ceiling = 1.0
		p, err := New(cfg)
		if err != nil {
			t.Fatalf("amount %v: %v", amount, err)
		}

		n := 4096
		l, r := stereoNoise(n, float64(amount*10))
		// Pad the tail so the limiter look-ahead flushes.
		pad := p.Latency()
		l = append(l, make([]float64, pad)...)
		r = append(r, make([]float64, pad)...)

		inSum := make([]float64, n)
		for i := 0; i < n; i++ {
			inSum[i] = l[i] + r[i]
		}
		if err := p.Process(l, r); err != nil {
			t.Fatal(err)
		}
		for i := pad; i < n; i++ {
			got := l[i] + r[i]
			if math.Abs(got-inSum[i-pad]) > 2e-12 {
				t.Fatalf("amount %v: mono sum drift at %d: got %.12f want %.12f",
					amount, i, got, inSum[i-pad])
			}
		}
	}
}

func TestSpeakerBypass(t *testing.T) {
	cfg := PresetSpeakerLike(testSR)
	cfg.Monitor = MonitorSpeaker
	p, _ := New(cfg)
	l, r := stereoNoise(1024, 1)
	wantL, wantR := append([]float64(nil), l...), append([]float64(nil), r...)
	if err := p.Process(l, r); err != nil {
		t.Fatal(err)
	}
	for i := range l {
		if l[i] != wantL[i] || r[i] != wantR[i] {
			t.Fatalf("speaker monitoring must pass through untouched at %d", i)
		}
	}
}

func TestPeakCeiling(t *testing.T) {
	cfg := PresetSpeakerLike(testSR)
	cfg.Ceiling = 0.89
	p, _ := New(cfg)

	n := 2048
	l := make([]float64, n)
	r := make([]float64, n)
	// Transient spikes well above full scale on alternating channels.
	for i := range l {
		if i%37 == 0 {
			l[i] = 1.6
		}
		if i%53 == 0 {
			r[i] = -1.5
		}
	}
	l = append(l, make([]float64, p.Latency()+8)...)
	r = append(r, make([]float64, p.Latency()+8)...)
	if err := p.Process(l, r); err != nil {
		t.Fatal(err)
	}
	for i := range l {
		if math.Abs(l[i]) > cfg.Ceiling+1e-12 || math.Abs(r[i]) > cfg.Ceiling+1e-12 {
			t.Fatalf("peak exceeds ceiling at %d: L=%.6f R=%.6f", i, l[i], r[i])
		}
	}
}

func TestCenterDialogueUnaffectedByReflections(t *testing.T) {
	// Fully coherent centre content (L == R) must be identical regardless of
	// the reflection amount, because the reflection is Side-derived.
	base := PresetSpeakerLike(testSR)

	run := func(refl float64) []float64 {
		cfg := base
		cfg.ReflectionAmount = refl
		p, _ := New(cfg)
		n := 2048
		l, r := make([]float64, n), make([]float64, n)
		for i := range l {
			v := 0.6 * math.Sin(2*math.Pi*440*float64(i)/testSR)
			l[i], r[i] = v, v
		}
		if err := p.Process(l, r); err != nil {
			t.Fatal(err)
		}
		return l
	}

	a := run(0)
	b := run(0.9)
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-12 {
			t.Fatalf("centre content changed with reflection amount at %d", i)
		}
	}
}

func TestOffPresetIsIdentity(t *testing.T) {
	cfg := PresetOff(testSR)
	p, _ := New(cfg)
	if p.sideMix != 0 || p.sideKeep != 1 {
		t.Fatalf("off preset must be an identity mix, got keep=%v mix=%v",
			p.sideKeep, p.sideMix)
	}
	l, r := stereoNoise(512, 2)
	wantL, wantR := append([]float64(nil), l...), append([]float64(nil), r...)
	pad := p.Latency()
	l = append(l, make([]float64, pad)...)
	r = append(r, make([]float64, pad)...)
	if err := p.Process(l, r); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(wantL); i++ {
		if math.Abs(l[i+pad]-wantL[i]) > 1e-12 || math.Abs(r[i+pad]-wantR[i]) > 1e-12 {
			t.Fatalf("off preset altered signal at %d", i)
		}
	}
}

func TestHardPanBleedsToContralateral(t *testing.T) {
	cfg := DefaultConfig(testSR)
	cfg.Amount = 0.5
	p, _ := New(cfg)
	n := 4096
	l := make([]float64, n)
	r := make([]float64, n)
	for i := range l {
		l[i] = math.Sin(2 * math.Pi * 300 * float64(i) / testSR)
	}
	if err := p.Process(l, r); err != nil {
		t.Fatal(err)
	}
	// After the direct delay fills, the silent right channel must receive
	// a low-passed, delayed copy of the left channel.
	idx := p.directDelay.length() + 64
	maxR := 0.0
	for i := idx; i < n-p.Latency()-1; i++ {
		if v := math.Abs(r[i]); v > maxR {
			maxR = v
		}
	}
	if maxR < 0.01 {
		t.Fatalf("expected contralateral bleed, got max |R| = %v", maxR)
	}
}

func TestInvalidInputs(t *testing.T) {
	if _, err := New(DefaultConfig(0)); err == nil {
		t.Fatal("expected error for zero sample rate")
	}
	p, _ := New(DefaultConfig(testSR))
	if err := p.Process(make([]float64, 2), make([]float64, 3)); err == nil {
		t.Fatal("expected error for mismatched channel lengths")
	}
	if err := p.ProcessInterleaved([]float64{0.1, 0.2, 0.3}); err == nil {
		t.Fatal("expected error for odd interleaved length")
	}
}
