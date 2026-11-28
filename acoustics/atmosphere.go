package acoustics

import (
	"fmt"
	"math"
)

const (
	referenceTemperatureK = 293.15
	referencePressureKpa  = 101.325
	tripleTemperatureK    = 273.16
)

// Atmosphere contains the meteorological inputs used by ISO 9613-1.
type Atmosphere struct {
	TemperatureC            float64 `json:"temperature_c"`
	RelativeHumidityPercent float64 `json:"relative_humidity_percent"`
	PressureKpa             float64 `json:"pressure_kpa"`
}

// Validate checks values that otherwise produce undefined absorption results.
func (a Atmosphere) Validate() error {
	if math.IsNaN(a.TemperatureC) || math.IsInf(a.TemperatureC, 0) ||
		a.TemperatureC < -50 || a.TemperatureC > 80 {
		return fmt.Errorf("temperature_c out of range: %v", a.TemperatureC)
	}
	if math.IsNaN(a.RelativeHumidityPercent) || math.IsInf(a.RelativeHumidityPercent, 0) ||
		a.RelativeHumidityPercent < 0 || a.RelativeHumidityPercent > 100 {
		return fmt.Errorf("relative_humidity_percent out of range: %v", a.RelativeHumidityPercent)
	}
	if math.IsNaN(a.PressureKpa) || math.IsInf(a.PressureKpa, 0) ||
		a.PressureKpa <= 0 || a.PressureKpa > 300 {
		return fmt.Errorf("pressure_kpa out of range: %v", a.PressureKpa)
	}
	return nil
}

func (a Atmosphere) temperatureK() float64 {
	return a.TemperatureC + 273.15
}

// SpeedOfSoundMPS returns an air-temperature-corrected sound speed.
func (a Atmosphere) SpeedOfSoundMPS() float64 {
	return 343.2 * math.Sqrt(a.temperatureK()/referenceTemperatureK)
}

// SaturationPressureKpa returns saturation vapour pressure in kPa.
func (a Atmosphere) SaturationPressureKpa() float64 {
	t := a.temperatureK()
	exponent := -6.8346*math.Pow(tripleTemperatureK/t, 1.261) + 4.6151
	return referencePressureKpa * math.Pow(10, exponent)
}

// WaterVapourMolarConcentration returns the mole fraction h used by ISO 9613-1.
func (a Atmosphere) WaterVapourMolarConcentration() float64 {
	rh := a.RelativeHumidityPercent / 100
	return rh * a.SaturationPressureKpa() / a.PressureKpa
}

// RelaxationFrequencies returns the oxygen and nitrogen relaxation frequencies.
func (a Atmosphere) RelaxationFrequencies() (oxygenHz, nitrogenHz float64) {
	t := a.temperatureK()
	h := a.WaterVapourMolarConcentration()
	pressureRatio := a.PressureKpa / referencePressureKpa
	oxygenHz = pressureRatio *
		(24 + 4.04e4*h*(0.02+h)/(0.391+h))
	nitrogenHz = pressureRatio * math.Pow(t/referenceTemperatureK, -0.5) *
		(9 + 280*h*math.Exp(-4.170*(math.Pow(t/referenceTemperatureK, -1.0/3.0)-1)))
	return oxygenHz, nitrogenHz
}

// AirAbsorptionDBPerM returns the ISO 9613-1 pure-tone attenuation coefficient.
func (a Atmosphere) AirAbsorptionDBPerM(frequencyHz float64) float64 {
	t := a.temperatureK()
	ratioT := t / referenceTemperatureK
	pressureRatio := referencePressureKpa / a.PressureKpa
	oxygen, nitrogen := a.RelaxationFrequencies()
	f2 := frequencyHz * frequencyHz

	thermal := 1.84e-11 * pressureRatio * math.Sqrt(ratioT)
	relaxation := math.Pow(ratioT, -2.5) * (0.01275*math.Exp(-2239.1/t)/(oxygen+f2/oxygen) +
		0.1068*math.Exp(-3352.0/t)/(nitrogen+f2/nitrogen))
	return 8.686 * f2 * (thermal + relaxation)
}

// AirAttenuationDB returns the total atmospheric loss over pathLengthM.
func (a Atmosphere) AirAttenuationDB(frequencyHz, pathLengthM float64) float64 {
	return a.AirAbsorptionDBPerM(frequencyHz) * math.Max(0, pathLengthM)
}

// AirPressureGain returns the pressure-amplitude gain after air absorption.
func (a Atmosphere) AirPressureGain(frequencyHz, pathLengthM float64) float64 {
	lossDB := a.AirAttenuationDB(frequencyHz, pathLengthM)
	return math.Pow(10, -lossDB/20)
}
