package acoustics

import (
	"math"
	"testing"
)

func movingScenario() Scenario {
	atmosphere := testAtmosphere()
	return Scenario{
		Name:               "test-pass-by",
		Listener:           Position{},
		ReferenceDistanceM: 1,
		Environment:        atmosphere,
		Reverb: ReverbConfig{
			Enabled:      true,
			RoomVolumeM3: 12000,
			RT60Sec:      2.5,
			ReverbPathM:  50,
		},
		Trajectory: Trajectory{
			{TimeSec: 0, Position: Position{X: -2400, Y: 5}},
			{TimeSec: 20, Position: Position{X: 0, Y: 5}},
			{TimeSec: 40, Position: Position{X: 2400, Y: 5}},
		},
		Sample:  SampleConfig{StartSec: 10, EndSec: 30, StepSec: 0.25},
		BandsHz: []float64{63, 125, 250, 500, 1000, 2000, 4000, 8000, 16000},
	}
}

func TestAnalyzeProducesFrequencyTimeGrid(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Frames) != 81 {
		t.Fatalf("frame count = %d, want 81", len(report.Frames))
	}
	for i, frame := range report.Frames {
		if len(frame.Bands) != len(report.BandsHz) {
			t.Fatalf("frame %d has %d bands, want %d", i, len(frame.Bands), len(report.BandsHz))
		}
		wantTime := 10 + float64(i)*0.25
		if math.Abs(frame.ArrivalTimeSec-wantTime) > 1e-12 {
			t.Fatalf("frame %d time = %v, want %v", i, frame.ArrivalTimeSec, wantTime)
		}
	}
}

func TestAirAbsorptionRisesAcrossBandsPerFrame(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	for i, frame := range report.Frames {
		for j := 1; j < len(frame.Bands); j++ {
			if frame.Bands[j].AirAbsorptionDB <= frame.Bands[j-1].AirAbsorptionDB {
				t.Fatalf("frame %d: air loss at %v Hz is not above %v Hz",
					i, frame.Bands[j].FrequencyHz, frame.Bands[j-1].FrequencyHz)
			}
		}
	}
}

func TestAirAbsorptionVariesOverTime(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	far := report.Frames[0]
	near := report.Frames[40]
	if far.DistanceM <= near.DistanceM {
		t.Fatalf("expected far frame %v m > near frame %v m", far.DistanceM, near.DistanceM)
	}
	farHigh := far.Bands[len(far.Bands)-1].AirAbsorptionDB
	nearHigh := near.Bands[len(near.Bands)-1].AirAbsorptionDB
	if farHigh <= nearHigh+60 {
		t.Fatalf("16 kHz air loss far=%v dB near=%v dB, expected a large time change",
			farHigh, nearHigh)
	}
}

func TestDirectGainIsNotOneBroadbandValue(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	frame := report.Frames[0]
	low := frame.Bands[0].DirectPressureGain
	high := frame.Bands[len(frame.Bands)-1].DirectPressureGain
	deltaDB := 20 * math.Log10(low/high)
	if deltaDB < 10 {
		t.Fatalf("63 Hz to 16 kHz direct gain delta = %.2f dB, expected band separation", deltaDB)
	}
}

func TestDistanceTermIsSharedWithinFrame(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	for i, frame := range report.Frames {
		want := DistancePressureGain(frame.DistanceM, report.ReferenceDistanceM)
		if math.Abs(frame.DistancePressureGain-want) > 1e-12 {
			t.Fatalf("frame %d distance gain = %v, want %v", i, frame.DistancePressureGain, want)
		}
	}
}

func TestPropagationDelayMatchesTravelDistance(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	for i, frame := range report.Frames {
		wantMs := frame.DistanceM / frame.SpeedOfSoundMPS * 1000
		if math.Abs(frame.PropagationDelayMs-wantMs) > 1e-6 {
			t.Fatalf("frame %d delay = %v ms, want %v ms", i, frame.PropagationDelayMs, wantMs)
		}
		if frame.EmissionTimeSec >= frame.ArrivalTimeSec {
			t.Fatalf("frame %d emission time is not before arrival", i)
		}
	}
}

func TestWetRatioChangesWithDistance(t *testing.T) {
	report, err := Analyze(movingScenario())
	if err != nil {
		t.Fatal(err)
	}
	far := report.Frames[0].Bands[4].WetRatio
	near := report.Frames[40].Bands[4].WetRatio
	if !(near < far && near > 0 && far < 1) {
		t.Fatalf("wet ratio near=%v far=%v; want 0 < near < far < 1", near, far)
	}
}

func TestScenarioValidation(t *testing.T) {
	bad := movingScenario()
	bad.Sample.StepSec = 0
	if _, err := Analyze(bad); err == nil {
		t.Fatal("expected zero sample step to fail")
	}
	bad = movingScenario()
	bad.Trajectory[1].TimeSec = bad.Trajectory[0].TimeSec
	if _, err := Analyze(bad); err == nil {
		t.Fatal("expected duplicate waypoint time to fail")
	}
}
