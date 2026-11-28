package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"testing"

	"spatialevidence/acoustics"
)

func testReport(t *testing.T) acoustics.Report {
	t.Helper()
	report, err := acoustics.Analyze(acoustics.Scenario{
		Name:               "output-test",
		ReferenceDistanceM: 1,
		Environment: acoustics.Atmosphere{
			TemperatureC:            20,
			RelativeHumidityPercent: 50,
			PressureKpa:             101.325,
		},
		Trajectory: acoustics.Trajectory{
			{TimeSec: 0, Position: acoustics.Position{X: 10}},
		},
		Sample:  acoustics.SampleConfig{StartSec: 0, EndSec: 1, StepSec: 0.5},
		BandsHz: []float64{1000, 16000},
	})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestWriteCSVHasFrameBandRows(t *testing.T) {
	report := testReport(t)
	var buffer bytes.Buffer
	if err := writeCSV(&buffer, report); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&buffer).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	wantRows := 1 + len(report.Frames)*len(report.BandsHz)
	if len(records) != wantRows {
		t.Fatalf("CSV rows = %d, want %d", len(records), wantRows)
	}
	if len(records[0]) != len(csvHeader) {
		t.Fatalf("CSV columns = %d, want %d", len(records[0]), len(csvHeader))
	}
}

func TestWriteJSONIsRoundTrippable(t *testing.T) {
	report := testReport(t)
	var buffer bytes.Buffer
	if err := writeJSON(&buffer, report); err != nil {
		t.Fatal(err)
	}
	var decoded acoustics.Report
	if err := json.Unmarshal(buffer.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Frames) != len(report.Frames) {
		t.Fatalf("JSON frames = %d, want %d", len(decoded.Frames), len(report.Frames))
	}
}
