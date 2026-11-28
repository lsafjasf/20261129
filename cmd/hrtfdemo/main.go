package main

import (
	"fmt"
	"math"
	"math/cmplx"

	"hrtfinterp"
)

func main() {
	bins := hrtfinterp.DefaultBins
	table := hrtfinterp.SyntheticTable(30, 45, bins)

	const (
		elevation      = 0.0
		startAz, endAz = 300.0, 360.0
		step           = 2.0
		phaseJump      = math.Pi / 3
		dipFrac        = 0.25
		ipdThreshold   = math.Pi / 3
	)

	methods := []struct {
		name string
		m    hrtfinterp.Method
	}{
		{"complex-linear     ", hrtfinterp.Linear},
		{"phase-preserving   ", hrtfinterp.PhasePreserving},
		{"magnitude-only     ", hrtfinterp.Magnitude},
	}

	fmt.Println("fast head-turn sweep: azimuth 300 -> 360 deg, 2 deg steps, el 0")
	fmt.Printf("table grid: az every 30 deg, el every 45 deg, %d bins\n\n", len(bins))

	for _, method := range methods {
		frames := hrtfinterp.Sweep(table, elevation, startAz, endAz, step, method.m)
		reversals := hrtfinterp.DetectReversals(frames, phaseJump, dipFrac)
		incons := hrtfinterp.DetectBinauralInconsistency(frames, phaseJump, dipFrac, ipdThreshold)

		fmt.Printf("method %s\n", method.name)
		fmt.Printf("  phase reversals: %d\n", len(reversals))
		for _, ev := range reversals {
			fmt.Printf("    az=%6.1f ear=%s bin=%d jump=%5.2f rad mag=%.4f\n",
				ev.Azimuth, ev.Ear, ev.Bin, ev.Jump, ev.Magnitude)
		}
		fmt.Printf("  binaural inconsistencies: %d\n", len(incons))
		for _, ic := range incons {
			fmt.Printf("    az=%6.1f bin=%d %s detail=%.3f\n",
				ic.Azimuth, ic.Bin, ic.Reason, ic.Detail)
		}
		for b, bin := range bins {
			points := hrtfinterp.IPD(frames, b)
			rmse, maxErr := ipdErrors(points, elevation, bin.Frequency)
			fmt.Printf("  bin %d (%4.0f Hz): maxIPDJump=%5.2f rad  IPD rmse vs truth=%5.3f  maxErr=%5.3f\n",
				b, bin.Frequency, hrtfinterp.MaxIPDJump(points), rmse, maxErr)
		}
		fmt.Println()
	}

	showNeighborhood(table)
}

func ipdErrors(points []hrtfinterp.IPDPoint, elevation, frequency float64) (rmse, maxErr float64) {
	var sumSq float64
	for _, p := range points {
		gt := groundTruthIPD(p.Azimuth, elevation, frequency)
		err := math.Abs(hrtfinterp.WrapPi(p.IPD - gt))
		sumSq += err * err
		if err > maxErr {
			maxErr = err
		}
	}
	return math.Sqrt(sumSq / float64(len(points))), maxErr
}

func groundTruthIPD(azimuth, elevation, frequency float64) float64 {
	l := hrtfinterp.EarResponse(azimuth, elevation, frequency, true)
	r := hrtfinterp.EarResponse(azimuth, elevation, frequency, false)
	return hrtfinterp.WrapPi(cmplx.Phase(l) - cmplx.Phase(r))
}

func showNeighborhood(table *hrtfinterp.Table) {
	fmt.Println("neighborhood selection examples")
	for _, dir := range []struct{ az, el float64 }{
		{355, 10},
		{15, -60},
		{200, 95},
	} {
		n := table.Neighborhood(dir.az, dir.el)
		fmt.Printf("  request az=%6.1f el=%6.1f -> az [%6.1f,%6.1f] f=%.2f  el [%6.1f,%6.1f] f=%.2f\n",
			dir.az, dir.el, n.AzLo, n.AzHi, n.AzFrac, n.ElLo, n.ElHi, n.ElFrac)
	}
}
