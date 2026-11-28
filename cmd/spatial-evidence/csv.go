package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"

	"spatialevidence/acoustics"
)

var csvHeader = []string{
	"arrival_time_sec",
	"emission_time_sec",
	"distance_m",
	"propagation_delay_ms",
	"source_x",
	"source_y",
	"source_z",
	"distance_pressure_gain",
	"distance_attenuation_db",
	"frequency_hz",
	"air_absorption_db_per_m",
	"air_absorption_db",
	"air_pressure_gain",
	"direct_pressure_gain",
	"direct_energy",
	"reverb_path_air_db",
	"reverb_energy",
	"reverb_pressure_gain",
	"wet_ratio",
	"dry_ratio",
	"band_energy",
}

func writeCSV(w io.Writer, report acoustics.Report) error {
	writer := csv.NewWriter(w)
	if err := writer.Write(csvHeader); err != nil {
		return fmt.Errorf("write CSV header: %w", err)
	}
	for _, frame := range report.Frames {
		for _, band := range frame.Bands {
			record := []string{
				formatFloat(frame.ArrivalTimeSec),
				formatFloat(frame.EmissionTimeSec),
				formatFloat(frame.DistanceM),
				formatFloat(frame.PropagationDelayMs),
				formatFloat(frame.SourcePosition.X),
				formatFloat(frame.SourcePosition.Y),
				formatFloat(frame.SourcePosition.Z),
				formatFloat(frame.DistancePressureGain),
				formatFloat(frame.DistanceAttenuationDB),
				formatFloat(band.FrequencyHz),
				formatFloat(band.AirAbsorptionDBPerM),
				formatFloat(band.AirAbsorptionDB),
				formatFloat(band.AirPressureGain),
				formatFloat(band.DirectPressureGain),
				formatFloat(band.DirectEnergy),
				formatFloat(band.ReverbPathAirDB),
				formatFloat(band.ReverbEnergy),
				formatFloat(band.ReverbPressureGain),
				formatFloat(band.WetRatio),
				formatFloat(band.DryRatio),
				formatFloat(band.BandEnergy),
			}
			if err := writer.Write(record); err != nil {
				return fmt.Errorf("write CSV row: %w", err)
			}
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return fmt.Errorf("flush CSV: %w", err)
	}
	return nil
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'g', 12, 64)
}
