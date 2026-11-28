package lightfield

import (
	"math"
	"testing"
)

func calibratedFixture(t *testing.T) (MicrolensArray, *BrightnessTable) {
	t.Helper()
	array := testArray(t)
	flatSim := Simulator{Vignetting: 0.55, Crosstalk: 0.07, Noise: 0.001, Seed: 11}
	flat, err := flatSim.Uniform(array, 1.0)
	if err != nil {
		t.Fatal(err)
	}
	table, err := BuildBrightnessTable(flat, array)
	if err != nil {
		t.Fatal(err)
	}
	return array, table
}

func TestBrightnessTableAndUniformity(t *testing.T) {
	array, table := calibratedFixture(t)
	if len(table.Entries) != 81 {
		t.Fatalf("table has %d entries, want 81", len(table.Entries))
	}
	center, err := table.Entry(4, 4)
	if err != nil {
		t.Fatal(err)
	}
	left, err := table.Entry(0, 4)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(center.Gain-1) > 1e-9 {
		t.Fatalf("center gain = %g, want 1", center.Gain)
	}
	if left.Gain <= 1.2 {
		t.Fatalf("left-edge gain = %g, want > 1.2", left.Gain)
	}

	checkSim := Simulator{Vignetting: 0.55, Crosstalk: 0.07, Noise: 0.001, Seed: 29}
	check, err := checkSim.Uniform(array, 0.72)
	if err != nil {
		t.Fatal(err)
	}
	report, err := ValidateUniform(check, table, nil, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if report.MaxEdgeDeviationBefore < 20 {
		t.Fatalf("before deviation = %.3f%%, expected strong edge falloff", report.MaxEdgeDeviationBefore)
	}
	if report.MaxEdgeDeviationAfter > 0.5 || !report.Passed {
		t.Fatalf("after deviation = %.4f%%, passed=%v; want <= 0.5%%",
			report.MaxEdgeDeviationAfter, report.Passed)
	}
	if report.MaxEdgeDeviationAfter >= report.MaxEdgeDeviationBefore {
		t.Fatalf("correction did not improve uniformity: before %.3f%%, after %.3f%%",
			report.MaxEdgeDeviationBefore, report.MaxEdgeDeviationAfter)
	}
}

func TestContrastIsPreservedByFixedViewGain(t *testing.T) {
	array, table := calibratedFixture(t)
	sceneSim := Simulator{Vignetting: 0.55, Crosstalk: 0.07, Noise: 0.0012, Seed: 47}
	scene, err := sceneSim.TwoZone(array, 0.25, 0.75, 0.45)
	if err != nil {
		t.Fatal(err)
	}
	low := ImageRegion{XMin: 0.08, YMin: 0, XMax: 0.35, YMax: 1}
	high := ImageRegion{XMin: 0.62, YMin: 0, XMax: 0.92, YMax: 1}
	report, err := ValidateContrast(scene, table, nil, low, high, 3.0, 1e-7, 1.0)
	if err != nil {
		t.Fatal(err)
	}
	if report.MaxRatioDriftPct > 1e-7 || !report.Passed {
		t.Fatalf("contrast drift = %.12f%%, passed=%v; want <= 1e-7%%",
			report.MaxRatioDriftPct, report.Passed)
	}
	if report.MaxViewRatioSpreadPct > 0.5 {
		t.Fatalf("corrected contrast varies across views by %.12f%%", report.MaxViewRatioSpreadPct)
	}
	if report.MaxTrueErrorPct > 1.0 {
		t.Fatalf("corrected ratio differs from true ratio by %.4f%%", report.MaxTrueErrorPct)
	}
}

func TestFixedTableDoesNotNormalizeSceneExposure(t *testing.T) {
	array, table := calibratedFixture(t)
	viewColumn, viewRow := 0, 4
	means := make([]float64, 0, 2)
	for index, level := range []float64{0.3, 0.9} {
		sim := Simulator{Vignetting: 0.55, Crosstalk: 0.07, Noise: 0.001, Seed: int64(100 + index)}
		raw, err := sim.Uniform(array, level)
		if err != nil {
			t.Fatal(err)
		}
		view, err := ExtractView(raw, array, viewColumn, viewRow)
		if err != nil {
			t.Fatal(err)
		}
		corrected, err := table.CorrectView(view, viewColumn, viewRow)
		if err != nil {
			t.Fatal(err)
		}
		means = append(means, corrected.Mean())
	}
	gotRatio := means[1] / means[0]
	if math.Abs(gotRatio-3) > 0.005 {
		t.Fatalf("corrected exposure ratio = %.6f, want 3.0", gotRatio)
	}
}
