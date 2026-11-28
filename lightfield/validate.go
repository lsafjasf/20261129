package lightfield

import (
	"errors"
	"fmt"
	"math"
)

type ViewMeasurement struct {
	View          ViewCoord `json:"view"`
	Gain          float64   `json:"gain"`
	RawMean       float64   `json:"raw_mean"`
	CorrectedMean float64   `json:"corrected_mean"`
}

type UniformValidation struct {
	ReferenceRawMean       float64           `json:"reference_raw_mean"`
	ReferenceCorrectedMean float64           `json:"reference_corrected_mean"`
	MaxEdgeDeviationBefore float64           `json:"max_edge_deviation_before_pct"`
	MaxEdgeDeviationAfter  float64           `json:"max_edge_deviation_after_pct"`
	TolerancePct           float64           `json:"tolerance_pct"`
	Views                  []ViewMeasurement `json:"views"`
	Passed                 bool              `json:"passed"`
}

type ImageRegion struct {
	XMin float64 `json:"x_min"`
	YMin float64 `json:"y_min"`
	XMax float64 `json:"x_max"`
	YMax float64 `json:"y_max"`
}

type ContrastMeasurement struct {
	View              ViewCoord `json:"view"`
	Gain              float64   `json:"gain"`
	RawLowMean        float64   `json:"raw_low_mean"`
	RawHighMean       float64   `json:"raw_high_mean"`
	CorrectedLowMean  float64   `json:"corrected_low_mean"`
	CorrectedHighMean float64   `json:"corrected_high_mean"`
	RawRatio          float64   `json:"raw_ratio"`
	CorrectedRatio    float64   `json:"corrected_ratio"`
	RatioDriftPct     float64   `json:"ratio_drift_pct"`
	TrueErrorPct      float64   `json:"true_ratio_error_pct"`
}

type ContrastValidation struct {
	TrueRatio             float64               `json:"true_ratio"`
	PreservationTolerance float64               `json:"preservation_tolerance_pct"`
	AccuracyTolerance     float64               `json:"accuracy_tolerance_pct"`
	MaxRatioDriftPct      float64               `json:"max_ratio_drift_pct"`
	MaxTrueErrorPct       float64               `json:"max_true_ratio_error_pct"`
	MaxViewRatioSpreadPct float64               `json:"max_view_ratio_spread_pct"`
	Views                 []ContrastMeasurement `json:"views"`
	Passed                bool                  `json:"passed"`
}

// DefaultValidationViews selects the center, four side edges, and four corners.
func DefaultValidationViews(grid ViewGrid) []ViewCoord {
	cx, cy := grid.CenterIndex()
	points := [][2]int{
		{cx, cy},
		{0, cy}, {grid.Columns - 1, cy},
		{cx, 0}, {cx, grid.Rows - 1},
		{0, 0}, {grid.Columns - 1, 0},
		{0, grid.Rows - 1}, {grid.Columns - 1, grid.Rows - 1},
	}
	views := make([]ViewCoord, 0, len(points))
	for _, point := range points {
		view, err := grid.Coord(point[0], point[1])
		if err == nil {
			views = append(views, view)
		}
	}
	return views
}

func ValidateUniform(raw *GrayImage, table *BrightnessTable, views []ViewCoord, tolerancePct float64) (UniformValidation, error) {
	var report UniformValidation
	if raw == nil || table == nil {
		return report, errors.New("raw image and brightness table are required")
	}
	if tolerancePct <= 0 {
		return report, errors.New("uniformity tolerance must be positive")
	}
	if len(views) == 0 {
		views = DefaultValidationViews(table.Array.Views)
	}
	report.TolerancePct = tolerancePct
	centerColumn, centerRow := table.Array.Views.CenterIndex()
	centerRaw := 0.0
	centerCorrected := 0.0
	centerFound := false
	for _, view := range views {
		extracted, err := ExtractView(raw, table.Array, view.Column, view.Row)
		if err != nil {
			return report, err
		}
		entry, err := table.Entry(view.Column, view.Row)
		if err != nil {
			return report, err
		}
		corrected, err := table.CorrectView(extracted, view.Column, view.Row)
		if err != nil {
			return report, err
		}
		measurement := ViewMeasurement{
			View:          view,
			Gain:          entry.Gain,
			RawMean:       extracted.Mean(),
			CorrectedMean: corrected.Mean(),
		}
		if view.Column == centerColumn && view.Row == centerRow {
			centerRaw = measurement.RawMean
			centerCorrected = measurement.CorrectedMean
			report.ReferenceRawMean = centerRaw
			report.ReferenceCorrectedMean = centerCorrected
			centerFound = true
		}
		report.Views = append(report.Views, measurement)
	}
	if !centerFound {
		return report, errors.New("validation views must include the center view")
	}
	if centerRaw <= 0 || centerCorrected <= 0 {
		return report, errors.New("center view mean must be positive")
	}
	for _, measurement := range report.Views {
		before := math.Abs(measurement.RawMean-centerRaw) / centerRaw * 100
		after := math.Abs(measurement.CorrectedMean-centerCorrected) / centerCorrected * 100
		report.MaxEdgeDeviationBefore = math.Max(report.MaxEdgeDeviationBefore, before)
		report.MaxEdgeDeviationAfter = math.Max(report.MaxEdgeDeviationAfter, after)
	}
	report.Passed = report.MaxEdgeDeviationAfter <= tolerancePct
	return report, nil
}

func ValidateContrast(
	raw *GrayImage,
	table *BrightnessTable,
	views []ViewCoord,
	lowRegion, highRegion ImageRegion,
	trueRatio, preservationTolerancePct, accuracyTolerancePct float64,
) (ContrastValidation, error) {
	var report ContrastValidation
	if raw == nil || table == nil {
		return report, errors.New("raw image and brightness table are required")
	}
	if trueRatio <= 0 {
		return report, errors.New("true scene ratio must be positive")
	}
	if preservationTolerancePct < 0 || accuracyTolerancePct < 0 {
		return report, errors.New("contrast tolerances must be non-negative")
	}
	if len(views) == 0 {
		views = DefaultValidationViews(table.Array.Views)
	}
	report.TrueRatio = trueRatio
	report.PreservationTolerance = preservationTolerancePct
	report.AccuracyTolerance = accuracyTolerancePct
	minRatio, maxRatio := math.Inf(1), math.Inf(-1)
	for _, view := range views {
		extracted, err := ExtractView(raw, table.Array, view.Column, view.Row)
		if err != nil {
			return report, err
		}
		corrected, err := table.CorrectView(extracted, view.Column, view.Row)
		if err != nil {
			return report, err
		}
		rawLow, err := meanRegion(extracted, lowRegion)
		if err != nil {
			return report, err
		}
		rawHigh, err := meanRegion(extracted, highRegion)
		if err != nil {
			return report, err
		}
		corrLow, err := meanRegion(corrected, lowRegion)
		if err != nil {
			return report, err
		}
		corrHigh, err := meanRegion(corrected, highRegion)
		if err != nil {
			return report, err
		}
		if rawLow <= 0 || corrLow <= 0 {
			return report, errors.New("low-radiance region mean must be positive")
		}
		entry, err := table.Entry(view.Column, view.Row)
		if err != nil {
			return report, err
		}
		rawRatio := rawHigh / rawLow
		correctedRatio := corrHigh / corrLow
		drift := math.Abs(correctedRatio-rawRatio) / rawRatio * 100
		trueError := math.Abs(correctedRatio-trueRatio) / trueRatio * 100
		report.Views = append(report.Views, ContrastMeasurement{
			View:              view,
			Gain:              entry.Gain,
			RawLowMean:        rawLow,
			RawHighMean:       rawHigh,
			CorrectedLowMean:  corrLow,
			CorrectedHighMean: corrHigh,
			RawRatio:          rawRatio,
			CorrectedRatio:    correctedRatio,
			RatioDriftPct:     drift,
			TrueErrorPct:      trueError,
		})
		report.MaxRatioDriftPct = math.Max(report.MaxRatioDriftPct, drift)
		report.MaxTrueErrorPct = math.Max(report.MaxTrueErrorPct, trueError)
		minRatio = math.Min(minRatio, correctedRatio)
		maxRatio = math.Max(maxRatio, correctedRatio)
	}
	if len(report.Views) == 0 {
		return report, errors.New("no validation views supplied")
	}
	midpoint := (minRatio + maxRatio) / 2
	if midpoint > 0 {
		report.MaxViewRatioSpreadPct = (maxRatio - minRatio) / midpoint * 100
	}
	report.Passed = report.MaxRatioDriftPct <= preservationTolerancePct &&
		report.MaxTrueErrorPct <= accuracyTolerancePct
	return report, nil
}

func meanRegion(im *GrayImage, region ImageRegion) (float64, error) {
	if region.XMin < 0 || region.YMin < 0 || region.XMax > 1 || region.YMax > 1 ||
		region.XMin >= region.XMax || region.YMin >= region.YMax {
		return 0, fmt.Errorf("invalid normalized region %+v", region)
	}
	x0 := int(math.Floor(region.XMin * float64(im.Width)))
	y0 := int(math.Floor(region.YMin * float64(im.Height)))
	x1 := int(math.Ceil(region.XMax * float64(im.Width)))
	y1 := int(math.Ceil(region.YMax * float64(im.Height)))
	return im.RegionMean(x0, y0, x1, y1)
}
