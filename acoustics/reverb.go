package acoustics

import (
	"fmt"
	"math"
)

// ReverbConfig describes a diffuse-field estimate based on Sabine absorption.
// ReverbPathM is the characteristic air path travelled by reflected energy.
type ReverbConfig struct {
	Enabled      bool    `json:"enabled"`
	RoomVolumeM3 float64 `json:"room_volume_m3"`
	RT60Sec      float64 `json:"rt60_sec"`
	ReverbPathM  float64 `json:"reverb_path_m"`
}

// ReverbModel is the frequency-independent room geometry shared by every band.
type ReverbModel struct {
	Enabled           bool    `json:"enabled"`
	AbsorptionAreaM2  float64 `json:"absorption_area_m2"`
	CriticalDistanceM float64 `json:"critical_distance_m"`
	BaselineEnergy    float64 `json:"baseline_energy"`
	PathM             float64 `json:"path_m"`
}

// BuildReverb validates the room inputs and derives the critical distance.
// Sabine's metric form is RT60 = 0.161 V / A.
func BuildReverb(cfg ReverbConfig) (ReverbModel, error) {
	if !cfg.Enabled {
		return ReverbModel{}, nil
	}
	if math.IsNaN(cfg.RoomVolumeM3) || cfg.RoomVolumeM3 <= 0 {
		return ReverbModel{}, fmt.Errorf("room_volume_m3 must be positive")
	}
	if math.IsNaN(cfg.RT60Sec) || cfg.RT60Sec <= 0 {
		return ReverbModel{}, fmt.Errorf("rt60_sec must be positive")
	}
	if math.IsNaN(cfg.ReverbPathM) || cfg.ReverbPathM < 0 {
		return ReverbModel{}, fmt.Errorf("reverb_path_m must be non-negative")
	}
	absorptionArea := 0.161 * cfg.RoomVolumeM3 / cfg.RT60Sec
	criticalDistance := math.Sqrt(absorptionArea / (16 * math.Pi))
	return ReverbModel{
		Enabled:           true,
		AbsorptionAreaM2:  absorptionArea,
		CriticalDistanceM: criticalDistance,
		BaselineEnergy:    1 / (criticalDistance * criticalDistance),
		PathM:             cfg.ReverbPathM,
	}, nil
}

// Energy returns the diffuse reverberant energy relative to the direct
// pressure-squared at the reference distance.
func (m ReverbModel) Energy(a Atmosphere, frequencyHz float64) float64 {
	if !m.Enabled {
		return 0
	}
	airGain := a.AirPressureGain(frequencyHz, m.PathM)
	return m.BaselineEnergy * airGain * airGain
}

// WetRatio returns the reverberant fraction of total band energy.
func WetRatio(directEnergy, reverbEnergy float64) float64 {
	total := directEnergy + reverbEnergy
	if total <= 0 {
		return 0
	}
	return reverbEnergy / total
}
