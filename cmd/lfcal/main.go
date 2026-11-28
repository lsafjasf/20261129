package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"lightfieldcorrection/lightfield"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "calibrate":
		err = runCalibrate(os.Args[2:])
	case "apply":
		err = runApply(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "lfcal:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  lfcal calibrate -flat flat.png -out table.json [geometry flags]
  lfcal apply -table table.json -raw raw.png -view-col N -view-row N -out view.png

geometry flags:
  -lens-rows 48 -lens-cols 48 -pitch-x 9 -pitch-y 9 -view-rows 9 -view-cols 9
  -origin-x and -origin-y default to the center of the first lens footprint`)
}

func runCalibrate(args []string) error {
	flags := flag.NewFlagSet("calibrate", flag.ContinueOnError)
	flatPath := flags.String("flat", "", "uniform flat-field raw PNG")
	outPath := flags.String("out", "", "brightness table JSON output")
	csvPath := flags.String("csv", "", "optional brightness table CSV output")
	lensRows := flags.Int("lens-rows", 0, "microlens rows")
	lensColumns := flags.Int("lens-cols", 0, "microlens columns")
	pitchX := flags.Float64("pitch-x", 0, "horizontal microlens pitch in sensor pixels")
	pitchY := flags.Float64("pitch-y", 0, "vertical microlens pitch in sensor pixels")
	viewRows := flags.Int("view-rows", 9, "sub-aperture view rows")
	viewColumns := flags.Int("view-cols", 9, "sub-aperture view columns")
	originX := flags.Float64("origin-x", math.NaN(), "center x of microlens (0,0)")
	originY := flags.Float64("origin-y", math.NaN(), "center y of microlens (0,0)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *flatPath == "" || *outPath == "" {
		return fmt.Errorf("-flat and -out are required")
	}
	views, err := lightfield.NewViewGrid(*viewColumns, *viewRows)
	if err != nil {
		return err
	}
	array, err := lightfield.NewMicrolensArray(*lensRows, *lensColumns, *pitchX, *pitchY, views)
	if err != nil {
		return err
	}
	if !math.IsNaN(*originX) {
		array.OriginX = *originX
	}
	if !math.IsNaN(*originY) {
		array.OriginY = *originY
	}
	flat, err := lightfield.LoadGrayPNG(*flatPath)
	if err != nil {
		return err
	}
	table, err := lightfield.BuildBrightnessTable(flat, array)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(*outPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := lightfield.SaveBrightnessTableJSON(*outPath, table); err != nil {
		return err
	}
	if *csvPath != "" {
		if err := lightfield.SaveBrightnessTableCSV(*csvPath, table); err != nil {
			return err
		}
	}
	fmt.Printf("calibrated %d views; center gain 1.0; table written to %s\n",
		len(table.Entries), *outPath)
	return nil
}

func runApply(args []string) error {
	flags := flag.NewFlagSet("apply", flag.ContinueOnError)
	tablePath := flags.String("table", "", "brightness table JSON")
	rawPath := flags.String("raw", "", "raw microlens PNG")
	viewColumn := flags.Int("view-col", -1, "view column")
	viewRow := flags.Int("view-row", -1, "view row")
	outPath := flags.String("out", "", "corrected view PNG")
	rawViewPath := flags.String("raw-view", "", "optional uncorrected view PNG")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *tablePath == "" || *rawPath == "" || *outPath == "" || *viewColumn < 0 || *viewRow < 0 {
		return fmt.Errorf("-table, -raw, -view-col, -view-row and -out are required")
	}
	table, err := lightfield.LoadBrightnessTableJSON(*tablePath)
	if err != nil {
		return err
	}
	raw, err := lightfield.LoadGrayPNG(*rawPath)
	if err != nil {
		return err
	}
	view, err := lightfield.ExtractView(raw, table.Array, *viewColumn, *viewRow)
	if err != nil {
		return err
	}
	corrected, err := table.CorrectView(view, *viewColumn, *viewRow)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(*outPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := lightfield.WriteGrayPNG(*outPath, corrected); err != nil {
		return err
	}
	if *rawViewPath != "" {
		if err := lightfield.WriteGrayPNG(*rawViewPath, view); err != nil {
			return err
		}
	}
	entry, err := table.Entry(*viewColumn, *viewRow)
	if err != nil {
		return err
	}
	fmt.Printf("view (%d,%d) u=%+d v=%+d gain %.6f; mean %.6f -> %.6f\n",
		*viewColumn, *viewRow, entry.View.U, entry.View.V, entry.Gain,
		view.Mean(), corrected.Mean())
	return nil
}
