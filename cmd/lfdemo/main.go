package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"lightfieldcorrection/lightfield"
)

type demoConfig struct {
	LensRows    int
	LensColumns int
	Pitch       float64
	ViewRows    int
	ViewColumns int
	Vignetting  float64
	Crosstalk   float64
	Noise       float64
}

type demoReport struct {
	Config    demoConfig                    `json:"config"`
	Array     lightfield.MicrolensArray     `json:"microlens_array"`
	Reference lightfield.ViewCoord          `json:"reference_view"`
	Uniform   lightfield.UniformValidation  `json:"uniform_validation"`
	Contrast  lightfield.ContrastValidation `json:"contrast_validation"`
	Outputs   map[string]string             `json:"outputs"`
	Passed    bool                          `json:"passed"`
}

func main() {
	outDir := flag.String("out", "artifacts", "output directory")
	flag.Parse()
	config := demoConfig{
		LensRows: 48, LensColumns: 48, Pitch: 9,
		ViewRows: 9, ViewColumns: 9,
		Vignetting: 0.58, Crosstalk: 0.065, Noise: 0.0012,
	}
	if err := run(*outDir, config); err != nil {
		fmt.Fprintln(os.Stderr, "lfdemo:", err)
		os.Exit(1)
	}
}

func run(outDir string, config demoConfig) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	views, err := lightfield.NewViewGrid(config.ViewColumns, config.ViewRows)
	if err != nil {
		return err
	}
	array, err := lightfield.NewMicrolensArray(
		config.LensRows, config.LensColumns, config.Pitch, config.Pitch, views)
	if err != nil {
		return err
	}
	report, err := buildAndWrite(outDir, config, array)
	if err != nil {
		return err
	}
	printSummary(report)
	return nil
}

func buildAndWrite(outDir string, config demoConfig, array lightfield.MicrolensArray) (demoReport, error) {
	var report demoReport
	report.Config = config
	report.Array = array
	report.Outputs = make(map[string]string)

	flatSim := lightfield.Simulator{
		Vignetting: config.Vignetting,
		Crosstalk:  config.Crosstalk,
		Noise:      config.Noise,
		Seed:       1001,
	}
	flat, err := flatSim.Uniform(array, 1.0)
	if err != nil {
		return report, err
	}
	table, err := lightfield.BuildBrightnessTable(flat, array)
	if err != nil {
		return report, err
	}
	report.Reference = table.ReferenceView

	checkSim := lightfield.Simulator{
		Vignetting: config.Vignetting,
		Crosstalk:  config.Crosstalk,
		Noise:      config.Noise,
		Seed:       2002,
	}
	uniformRaw, err := checkSim.Uniform(array, 0.72)
	if err != nil {
		return report, err
	}
	report.Uniform, err = lightfield.ValidateUniform(uniformRaw, table, nil, 0.5)
	if err != nil {
		return report, err
	}

	sceneSim := lightfield.Simulator{
		Vignetting: config.Vignetting,
		Crosstalk:  config.Crosstalk,
		Noise:      config.Noise,
		Seed:       3003,
	}
	const lowLevel, highLevel = 0.25, 0.78
	sceneRaw, err := sceneSim.TwoZone(array, lowLevel, highLevel, 0.5)
	if err != nil {
		return report, err
	}
	report.Contrast, err = lightfield.ValidateContrast(
		sceneRaw, table, nil,
		lightfield.ImageRegion{XMin: 0.05, YMin: 0, XMax: 0.38, YMax: 1},
		lightfield.ImageRegion{XMin: 0.62, YMin: 0, XMax: 0.95, YMax: 1},
		highLevel/lowLevel, 1e-7, 1.0,
	)
	if err != nil {
		return report, err
	}
	report.Passed = report.Uniform.Passed && report.Contrast.Passed

	if err := writeTables(outDir, table, report.Outputs); err != nil {
		return report, err
	}
	if err := writeRawAndViews(outDir, array, table, flat, uniformRaw, sceneRaw, &report); err != nil {
		return report, err
	}
	reportPath := filepath.Join(outDir, "validation.json")
	report.Outputs["validation"] = reportPath
	if err := writeJSON(reportPath, report); err != nil {
		return report, err
	}
	return report, nil
}

func writeTables(outDir string, table *lightfield.BrightnessTable, outputs map[string]string) error {
	type outputJob struct {
		name string
		path string
		fn   func(string) error
	}
	jobs := []outputJob{
		{"microlens_array", filepath.Join(outDir, "microlens_array.csv"),
			func(path string) error { return lightfield.SaveMicrolensArrayCSV(path, table.Array) }},
		{"view_coordinates", filepath.Join(outDir, "view_coordinates.csv"),
			func(path string) error { return lightfield.SaveViewCoordinatesCSV(path, table.Array) }},
		{"brightness_table_csv", filepath.Join(outDir, "brightness_table.csv"),
			func(path string) error { return lightfield.SaveBrightnessTableCSV(path, table) }},
		{"brightness_table_json", filepath.Join(outDir, "brightness_table.json"),
			func(path string) error { return lightfield.SaveBrightnessTableJSON(path, table) }},
	}
	for _, job := range jobs {
		if err := job.fn(job.path); err != nil {
			return fmt.Errorf("write %s: %w", job.name, err)
		}
		outputs[job.name] = job.path
	}
	geometryPath := filepath.Join(outDir, "microlens_array.json")
	if err := writeJSON(geometryPath, table.Array); err != nil {
		return err
	}
	outputs["microlens_array_json"] = geometryPath
	return nil
}

func writeRawAndViews(
	outDir string,
	array lightfield.MicrolensArray,
	table *lightfield.BrightnessTable,
	flat, uniform, scene *lightfield.GrayImage,
	report *demoReport,
) error {
	raws := []struct {
		name string
		path string
		img  *lightfield.GrayImage
	}{
		{"raw_flat", filepath.Join(outDir, "raw_flat.png"), flat},
		{"raw_uniform", filepath.Join(outDir, "raw_uniform.png"), uniform},
		{"raw_scene", filepath.Join(outDir, "raw_scene.png"), scene},
	}
	for _, raw := range raws {
		if err := lightfield.WriteGrayPNG(raw.path, raw.img); err != nil {
			return err
		}
		report.Outputs[raw.name] = raw.path
	}
	centerColumn, centerRow := array.Views.CenterIndex()
	namedViews := []struct {
		name   string
		column int
		row    int
	}{
		{"center", centerColumn, centerRow},
		{"left", 0, centerRow},
		{"right", array.Views.Columns - 1, centerRow},
		{"top", centerColumn, 0},
		{"bottom", centerColumn, array.Views.Rows - 1},
		{"top_left", 0, 0},
		{"top_right", array.Views.Columns - 1, 0},
		{"bottom_left", 0, array.Views.Rows - 1},
		{"bottom_right", array.Views.Columns - 1, array.Views.Rows - 1},
	}
	for _, named := range namedViews {
		view, err := lightfield.ExtractView(uniform, array, named.column, named.row)
		if err != nil {
			return err
		}
		corrected, err := table.CorrectView(view, named.column, named.row)
		if err != nil {
			return err
		}
		rawPath := filepath.Join(outDir, "view_"+named.name+"_raw.png")
		correctedPath := filepath.Join(outDir, "view_"+named.name+"_corrected.png")
		if err := lightfield.WriteGrayPNG(rawPath, view); err != nil {
			return err
		}
		if err := lightfield.WriteGrayPNG(correctedPath, corrected); err != nil {
			return err
		}
		report.Outputs[named.name+"_raw"] = rawPath
		report.Outputs[named.name+"_corrected"] = correctedPath
	}
	return nil
}

func printSummary(report demoReport) {
	array := report.Array
	fmt.Printf("microlens array: %dx%d, pitch %.2f px, views %dx%d, raw %dx%d px\n",
		array.Rows, array.Columns, array.PitchX,
		array.Views.Rows, array.Views.Columns,
		array.Bounds().Width, array.Bounds().Height)
	fmt.Printf("uniform target: raw edge deviation %.3f%% -> corrected %.4f%%\n",
		report.Uniform.MaxEdgeDeviationBefore, report.Uniform.MaxEdgeDeviationAfter)
	leftU := -array.Views.Columns / 2
	for _, measurement := range report.Uniform.Views {
		if measurement.View.U == leftU || (measurement.View.U == 0 && measurement.View.V == 0) {
			fmt.Printf("  view (u=%+d,v=%+d): gain %.4f, mean %.4f -> %.4f\n",
				measurement.View.U, measurement.View.V, measurement.Gain,
				measurement.RawMean, measurement.CorrectedMean)
		}
	}
	fmt.Printf("two-zone contrast: true ratio %.4f, corrected error %.4f%%, drift %.2e%%\n",
		report.Contrast.TrueRatio, report.Contrast.MaxTrueErrorPct,
		report.Contrast.MaxRatioDriftPct)
	fmt.Printf("validation: %s; artifacts written to %s\n",
		passLabel(report.Passed), report.Outputs["validation"])
}

func passLabel(passed bool) string {
	if passed {
		return "PASS"
	}
	return "FAIL"
}

func writeJSON(path string, value any) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
