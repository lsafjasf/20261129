package acoustics

import (
	"math"
	"testing"
)

func testAtmosphere() Atmosphere {
	return Atmosphere{
		TemperatureC:            20,
		RelativeHumidityPercent: 50,
		PressureKpa:             101.325,
	}
}

func TestAirAbsorptionReferenceValues(t *testing.T) {
	a := testAtmosphere()
	cases := []struct {
		hz   float64
		want float64
	}{
		{8000, 0.013578391376983062},
		{16000, 0.04426443075693855},
	}
	for _, tc := range cases {
		got := a.AirAbsorptionDBPerM(tc.hz)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Fatalf("alpha(%v Hz) = %.12g, want %.12g", tc.hz, got, tc.want)
		}
	}
}

func TestAirAbsorptionRisesWithFrequency(t *testing.T) {
	a := testAtmosphere()
	frequencies := []float64{63, 125, 1000, 8000, 16000}
	previous := -1.0
	for _, hz := range frequencies {
		alpha := a.AirAbsorptionDBPerM(hz)
		if alpha <= previous {
			t.Fatalf("alpha(%v Hz) = %v, not above %v", hz, alpha, previous)
		}
		previous = alpha
	}
}

func TestAirAbsorptionAccumulatesWithDistance(t *testing.T) {
	a := testAtmosphere()
	lowLoss := a.AirAttenuationDB(1000, 1000)
	highLoss := a.AirAttenuationDB(16000, 1000)
	if highLoss <= lowLoss {
		t.Fatalf("16 kHz loss %.3f dB is not above 1 kHz loss %.3f dB", highLoss, lowLoss)
	}
	if highLoss < 40 {
		t.Fatalf("16 kHz loss over 1 km = %.3f dB, expected a clearly audible loss", highLoss)
	}
}

func TestAirPressureGainIsBandDependent(t *testing.T) {
	a := testAtmosphere()
	low := a.AirPressureGain(1000, 1000)
	high := a.AirPressureGain(16000, 1000)
	if !(high < low && low < 1) {
		t.Fatalf("air gains: 1 kHz=%v, 16 kHz=%v; want 0 < high < low < 1", low, high)
	}
}

func TestSpeedOfSound(t *testing.T) {
	got := testAtmosphere().SpeedOfSoundMPS()
	if math.Abs(got-343.2) > 1e-9 {
		t.Fatalf("speed of sound at 20 C = %v, want 343.2", got)
	}
}
