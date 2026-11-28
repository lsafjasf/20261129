package acoustics

import (
	"math"
	"testing"
)

func TestBuildReverbCriticalDistance(t *testing.T) {
	model, err := BuildReverb(ReverbConfig{
		Enabled:      true,
		RoomVolumeM3: 12000,
		RT60Sec:      2.5,
		ReverbPathM:  50,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantArea := 0.161 * 12000 / 2.5
	if math.Abs(model.AbsorptionAreaM2-wantArea) > 1e-12 {
		t.Fatalf("absorption area = %v, want %v", model.AbsorptionAreaM2, wantArea)
	}
	wantDistance := math.Sqrt(wantArea / (16 * math.Pi))
	if math.Abs(model.CriticalDistanceM-wantDistance) > 1e-12 {
		t.Fatalf("critical distance = %v, want %v", model.CriticalDistanceM, wantDistance)
	}
}

func TestReverbEnergyUsesSeparateAirPath(t *testing.T) {
	model, err := BuildReverb(ReverbConfig{
		Enabled:      true,
		RoomVolumeM3: 12000,
		RT60Sec:      2.5,
		ReverbPathM:  50,
	})
	if err != nil {
		t.Fatal(err)
	}
	a := testAtmosphere()
	low := model.Energy(a, 1000)
	high := model.Energy(a, 16000)
	if !(high < low && low < model.BaselineEnergy) {
		t.Fatalf("reverb energy low=%v high=%v baseline=%v", low, high, model.BaselineEnergy)
	}
}

func TestReverbDisabledProducesNoWetEnergy(t *testing.T) {
	model, err := BuildReverb(ReverbConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if model.Enabled || model.Energy(testAtmosphere(), 1000) != 0 {
		t.Fatalf("disabled reverb must have zero energy")
	}
}

func TestWetRatioAtEqualEnergies(t *testing.T) {
	if got := WetRatio(0.01, 0.01); math.Abs(got-0.5) > 1e-12 {
		t.Fatalf("wet ratio = %v, want 0.5", got)
	}
	if got := WetRatio(0, 0); got != 0 {
		t.Fatalf("wet ratio with zero energy = %v, want 0", got)
	}
}
