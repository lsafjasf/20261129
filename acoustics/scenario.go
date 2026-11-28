package acoustics

import (
	"fmt"
	"math"
)

// SampleConfig defines the arrival-time grid used for evidence frames.
type SampleConfig struct {
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	StepSec  float64 `json:"step_sec"`
}

// Scenario is the complete input for one moving-source analysis.
type Scenario struct {
	Name               string       `json:"name"`
	Listener           Position     `json:"listener"`
	ReferenceDistanceM float64      `json:"reference_distance_m"`
	Environment        Atmosphere   `json:"environment"`
	Reverb             ReverbConfig `json:"reverb"`
	Trajectory         Trajectory   `json:"trajectory"`
	Sample             SampleConfig `json:"sample"`
	BandsHz            []float64    `json:"bands_hz,omitempty"`
}

func (s *Scenario) applyDefaults() {
	if s.Name == "" {
		s.Name = "moving-source"
	}
	if s.ReferenceDistanceM == 0 {
		s.ReferenceDistanceM = 1
	}
	if s.Environment.TemperatureC == 0 &&
		s.Environment.RelativeHumidityPercent == 0 &&
		s.Environment.PressureKpa == 0 {
		s.Environment = Atmosphere{
			TemperatureC:            20,
			RelativeHumidityPercent: 50,
			PressureKpa:             101.325,
		}
	}
}

func (s Scenario) validate() error {
	if err := s.Environment.Validate(); err != nil {
		return err
	}
	if math.IsNaN(s.ReferenceDistanceM) || s.ReferenceDistanceM <= 0 {
		return fmt.Errorf("reference_distance_m must be positive")
	}
	if err := s.Trajectory.Validate(); err != nil {
		return err
	}
	if math.IsNaN(s.Sample.StartSec) || math.IsNaN(s.Sample.EndSec) ||
		math.IsInf(s.Sample.StartSec, 0) || math.IsInf(s.Sample.EndSec, 0) {
		return fmt.Errorf("sample times must be finite")
	}
	if s.Sample.EndSec < s.Sample.StartSec {
		return fmt.Errorf("sample end_sec must not precede start_sec")
	}
	if math.IsNaN(s.Sample.StepSec) || math.IsInf(s.Sample.StepSec, 0) || s.Sample.StepSec <= 0 {
		return fmt.Errorf("sample step_sec must be positive")
	}
	return nil
}

func frameCount(sample SampleConfig) int {
	span := sample.EndSec - sample.StartSec
	count := int(math.Floor(span/sample.StepSec+1e-9)) + 1
	return count
}
