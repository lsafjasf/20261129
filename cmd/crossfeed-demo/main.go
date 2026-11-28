// crossfeed-demo synthesizes a stereo test scene (centre dialogue plus
// hard-panned lateral sources), runs the headphone crossfeed, writes WAV
// files and prints mono-sum / peak statistics proving the safety properties.
package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"headphone-crossfeed/crossfeed"
)

const (
	sampleRate = 48000
	duration   = 2.0
)

func main() {
	outDir := "artifacts"
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fatal(err)
	}

	n := int(duration * sampleRate)
	left, right := synthesize(n)

	header := crossfeed.WAVHeader{
		SampleRate:    sampleRate,
		NumChannels:   2,
		BitsPerSample: 16,
		NumSamples:    uint32(n),
	}

	writeWAV(filepath.Join(outDir, "dry.wav"), header, left, right)

	// A full-scale-ceiling processor isolates the crossfeed stage so the
	// exact mono-sum identity can be demonstrated without limiter action.
	sumCfg := crossfeed.PresetSpeakerLike(sampleRate)
	sumCfg.Ceiling = 1.0
	sumProc, err := crossfeed.New(sumCfg)
	if err != nil {
		fatal(err)
	}
	sumL := append([]float64(nil), left...)
	sumR := append([]float64(nil), right...)
	if err := sumProc.Process(sumL, sumR); err != nil {
		fatal(err)
	}

	cfg := crossfeed.PresetSpeakerLike(sampleRate)
	cfg.Ceiling = 0.95
	proc, err := crossfeed.New(cfg)
	if err != nil {
		fatal(err)
	}

	xl := append([]float64(nil), left...)
	xr := append([]float64(nil), right...)
	if err := proc.Process(xl, xr); err != nil {
		fatal(err)
	}
	writeWAV(filepath.Join(outDir, "crossfeed.wav"), header, xl, xr)

	// Speaker monitoring must leave the signal untouched.
	sp := cfg
	sp.Monitor = crossfeed.MonitorSpeaker
	spProc, _ := crossfeed.New(sp)
	sl := append([]float64(nil), left...)
	sr := append([]float64(nil), right...)
	_ = spProc.Process(sl, sr)

	printStats("dry", left, right)
	printStats("crossfeed", xl, xr)
	printStats("speaker-bypass", sl, sr)

	maxSumErr := 0.0
	lat := sumProc.Latency()
	for i := lat; i < n; i++ {
		got := sumL[i] + sumR[i]
		want := left[i-lat] + right[i-lat]
		maxSumErr = math.Max(maxSumErr, math.Abs(got-want))
	}

	centreErr := maxCenterError()
	fmt.Printf("\nsafety checks (crossfeed stage, limiter inactive):\n")
	fmt.Printf("  max |(Lout+Rout) - (Lin+Rin)| = %.3e (expect ~0)\n", maxSumErr)
	fmt.Printf("  centre-dialogue deviation      = %.3e (reflection is Side-only)\n", centreErr)
	fmt.Printf("  ceiling 0.95 respected         = %v\n", underCeiling(xl, xr, 0.95))
	fmt.Printf("\nwrote %s and %s (latency: %d samples = %.3f ms)\n",
		filepath.Join(outDir, "dry.wav"),
		filepath.Join(outDir, "crossfeed.wav"),
		proc.Latency(), float64(proc.Latency())/sampleRate*1000)
}

func underCeiling(l, r []float64, ceiling float64) bool {
	for i := range l {
		if math.Abs(l[i]) > ceiling+1e-9 || math.Abs(r[i]) > ceiling+1e-9 {
			return false
		}
	}
	return true
}

// maxCenterError feeds a purely coherent centre signal (L == R) through the
// processor with two very different reflection amounts and reports the
// maximum deviation: it must stay at floating-point noise level.
func maxCenterError() float64 {
	n := int(0.5 * sampleRate)
	run := func(refl float64) []float64 {
		cfg := crossfeed.DefaultConfig(sampleRate)
		cfg.ReflectionAmount = refl
		p, err := crossfeed.New(cfg)
		if err != nil {
			fatal(err)
		}
		buf := make([]float64, n)
		for i := range buf {
			buf[i] = 0.5 * math.Sin(2*math.Pi*440*float64(i)/sampleRate)
		}
		other := append([]float64(nil), buf...)
		_ = p.Process(buf, other)
		return buf
	}
	a, b := run(0), run(0.9)
	m := 0.0
	for i := range a {
		m = math.Max(m, math.Abs(a[i]-b[i]))
	}
	return m
}

// synthesize builds a scene with a centre "dialogue" (identical L/R tone) and
// two hard-panned lateral sources occupying different frequency bands.
func synthesize(n int) ([]float64, []float64) {
	l := make([]float64, n)
	r := make([]float64, n)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		centre := 0.4 * math.Sin(2*math.Pi*350*t)
		leftOnly := 0.5 * math.Sin(2*math.Pi*800*t) * envelope(t, 0.2, 1.8)
		rightOnly := 0.5 * math.Sin(2*math.Pi*1200*t+0.7) * envelope(t, 0.4, 1.6)
		l[i] = centre + leftOnly
		r[i] = centre + rightOnly
	}
	return l, r
}

func envelope(t, attack, release float64) float64 {
	const total = duration
	a := clampF((t-0.05)/attack, 0, 1)
	r := clampF((total-t-0.05)/release, 0, 1)
	return math.Min(a, r)
}

func clampF(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

func writeWAV(path string, h crossfeed.WAVHeader, l, r []float64) {
	f, err := os.Create(path)
	if err != nil {
		fatal(err)
	}
	defer f.Close()
	if err := crossfeed.WriteWAV(f, h, l, r); err != nil {
		fatal(err)
	}
}

func printStats(label string, l, r []float64) {
	var peakL, peakR, maxSum float64
	for i := range l {
		peakL = math.Max(peakL, math.Abs(l[i]))
		peakR = math.Max(peakR, math.Abs(r[i]))
		maxSum = math.Max(maxSum, math.Abs(l[i]+r[i]))
	}
	fmt.Printf("%-15s peakL=%.4f peakR=%.4f max|L+R|=%.4f\n",
		label, peakL, peakR, maxSum)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
