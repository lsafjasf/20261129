package acoustics

import (
	"fmt"
	"math"
)

const schemaVersion = "1.0"

// Frame is one arrival-time snapshot. Distance and air terms are deliberately
// reported separately; only air absorption and reverb vary by band.
type Frame struct {
	ArrivalTimeSec        float64        `json:"arrival_time_sec"`
	EmissionTimeSec       float64        `json:"emission_time_sec"`
	SourcePosition        Position       `json:"source_position"`
	DistanceM             float64        `json:"distance_m"`
	PropagationDelayMs    float64        `json:"propagation_delay_ms"`
	SpeedOfSoundMPS       float64        `json:"speed_of_sound_mps"`
	DistancePressureGain  float64        `json:"distance_pressure_gain"`
	DistanceEnergyGain    float64        `json:"distance_energy_gain"`
	DistanceAttenuationDB float64        `json:"distance_attenuation_db"`
	Bands                 []BandEvidence `json:"bands"`
}

// BandEvidence separates the three mechanisms at one frequency/time point.
type BandEvidence struct {
	FrequencyHz         float64 `json:"frequency_hz"`
	AirAbsorptionDBPerM float64 `json:"air_absorption_db_per_m"`
	AirAbsorptionDB     float64 `json:"air_absorption_db"`
	AirPressureGain     float64 `json:"air_pressure_gain"`
	DirectPressureGain  float64 `json:"direct_pressure_gain"`
	DirectEnergy        float64 `json:"direct_energy"`
	ReverbPathAirDB     float64 `json:"reverb_path_air_db"`
	ReverbEnergy        float64 `json:"reverb_energy"`
	ReverbPressureGain  float64 `json:"reverb_pressure_gain"`
	WetRatio            float64 `json:"wet_ratio"`
	DryRatio            float64 `json:"dry_ratio"`
	BandEnergy          float64 `json:"band_energy"`
}

// Report is the machine-readable frequency/time evidence.
type Report struct {
	SchemaVersion      string       `json:"schema_version"`
	Scenario           string       `json:"scenario"`
	Listener           Position     `json:"listener"`
	ReferenceDistanceM float64      `json:"reference_distance_m"`
	Environment        Atmosphere   `json:"environment"`
	BandsHz            []float64    `json:"bands_hz"`
	Reverb             ReverbModel  `json:"reverb"`
	Sample             SampleConfig `json:"sample"`
	Frames             []Frame      `json:"frames"`
}

// Analyze evaluates a scenario without collapsing the three loss mechanisms
// into one broadband gain.
func Analyze(scenario Scenario) (Report, error) {
	scenario.applyDefaults()
	if err := scenario.validate(); err != nil {
		return Report{}, err
	}
	bands, err := validateBandCenters(scenario.BandsHz)
	if err != nil {
		return Report{}, err
	}
	reverb, err := BuildReverb(scenario.Reverb)
	if err != nil {
		return Report{}, err
	}
	count := frameCount(scenario.Sample)
	if count > 5_000_000 {
		return Report{}, fmt.Errorf("sample grid requests too many frames: %d", count)
	}

	speedOfSound := scenario.Environment.SpeedOfSoundMPS()
	report := Report{
		SchemaVersion:      schemaVersion,
		Scenario:           scenario.Name,
		Listener:           scenario.Listener,
		ReferenceDistanceM: scenario.ReferenceDistanceM,
		Environment:        scenario.Environment,
		BandsHz:            bands,
		Reverb:             reverb,
		Sample:             scenario.Sample,
		Frames:             make([]Frame, 0, count),
	}
	for i := 0; i < count; i++ {
		arrival := scenario.Sample.StartSec + float64(i)*scenario.Sample.StepSec
		emission, distance := solveEmissionTime(
			scenario.Trajectory, scenario.Listener, arrival, speedOfSound)
		report.Frames = append(report.Frames, buildFrame(
			arrival, emission, distance, speedOfSound, scenario, bands, reverb))
	}
	return report, nil
}

func buildFrame(
	arrival, emission, distance, speedOfSound float64,
	scenario Scenario, bands []float64, reverb ReverbModel,
) Frame {
	distanceGain := DistancePressureGain(distance, scenario.ReferenceDistanceM)
	frame := Frame{
		ArrivalTimeSec:        arrival,
		EmissionTimeSec:       emission,
		SourcePosition:        scenario.Trajectory.PositionAt(emission),
		DistanceM:             distance,
		PropagationDelayMs:    (arrival - emission) * 1000,
		SpeedOfSoundMPS:       speedOfSound,
		DistancePressureGain:  distanceGain,
		DistanceEnergyGain:    distanceGain * distanceGain,
		DistanceAttenuationDB: DistanceAttenuationDB(distance, scenario.ReferenceDistanceM),
		Bands:                 make([]BandEvidence, 0, len(bands)),
	}
	for _, hz := range bands {
		airDB := scenario.Environment.AirAttenuationDB(hz, distance)
		airGain := scenario.Environment.AirPressureGain(hz, distance)
		directPressure := distanceGain * airGain
		directEnergy := directPressure * directPressure
		reverbEnergy := reverb.Energy(scenario.Environment, hz)
		reverbPressure := math.Sqrt(reverbEnergy)
		wet := WetRatio(directEnergy, reverbEnergy)
		frame.Bands = append(frame.Bands, BandEvidence{
			FrequencyHz:         hz,
			AirAbsorptionDBPerM: scenario.Environment.AirAbsorptionDBPerM(hz),
			AirAbsorptionDB:     airDB,
			AirPressureGain:     airGain,
			DirectPressureGain:  directPressure,
			DirectEnergy:        directEnergy,
			ReverbPathAirDB:     scenario.Environment.AirAttenuationDB(hz, reverb.PathM),
			ReverbEnergy:        reverbEnergy,
			ReverbPressureGain:  reverbPressure,
			WetRatio:            wet,
			DryRatio:            1 - wet,
			BandEnergy:          directEnergy + reverbEnergy,
		})
	}
	return frame
}

func solveEmissionTime(
	trajectory Trajectory, listener Position, arrival, speedOfSound float64,
) (emissionTime, distanceM float64) {
	if speedOfSound <= 0 {
		return arrival, trajectory.PositionAt(arrival).DistanceTo(listener)
	}
	emissionTime = arrival
	for i := 0; i < 32; i++ {
		position := trajectory.PositionAt(emissionTime)
		distance := position.DistanceTo(listener)
		next := arrival - distance/speedOfSound
		if math.Abs(next-emissionTime) < 1e-10 {
			emissionTime = next
			break
		}
		emissionTime = next
	}
	position := trajectory.PositionAt(emissionTime)
	return emissionTime, position.DistanceTo(listener)
}
