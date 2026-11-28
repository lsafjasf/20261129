package lightfield

import (
	"errors"
	"fmt"
	"math"
)

// GainEntry is one row of the brightness correction table. FlatMean is the
// measured response to a uniform calibration field and Gain makes that response
// match the center view.
type GainEntry struct {
	View          ViewCoord `json:"view"`
	SensorOffsetX float64   `json:"sensor_offset_x"`
	SensorOffsetY float64   `json:"sensor_offset_y"`
	FlatMean      float64   `json:"flat_mean"`
	Gain          float64   `json:"gain"`
}

// BrightnessTable is a fixed photometric calibration. It must never be
// recomputed from the scene being corrected, otherwise real exposure and
// reflectance differences would be normalized away.
type BrightnessTable struct {
	Array             MicrolensArray `json:"microlens_array"`
	ReferenceView     ViewCoord      `json:"reference_view"`
	ReferenceFlatMean float64        `json:"reference_flat_mean"`
	Entries           []GainEntry    `json:"entries"`
}

func BuildBrightnessTable(flat *GrayImage, array MicrolensArray) (*BrightnessTable, error) {
	if flat == nil {
		return nil, errors.New("flat-field image is nil")
	}
	if err := array.Validate(); err != nil {
		return nil, err
	}
	centerColumn, centerRow := array.Views.CenterIndex()
	centerView, err := array.Views.Coord(centerColumn, centerRow)
	if err != nil {
		return nil, err
	}
	table := &BrightnessTable{
		Array:         array,
		ReferenceView: centerView,
		Entries:       make([]GainEntry, 0, array.Views.Count()),
	}
	centerMean, err := extractViewMean(flat, array, centerColumn, centerRow)
	if err != nil {
		return nil, err
	}
	if centerMean <= 0 || math.IsNaN(centerMean) || math.IsInf(centerMean, 0) {
		return nil, fmt.Errorf("center flat-field mean must be positive and finite, got %g", centerMean)
	}
	table.ReferenceFlatMean = centerMean
	for row := 0; row < array.Views.Rows; row++ {
		for column := 0; column < array.Views.Columns; column++ {
			view, err := array.Views.Coord(column, row)
			if err != nil {
				return nil, err
			}
			mean, err := extractViewMean(flat, array, column, row)
			if err != nil {
				return nil, err
			}
			if mean <= 0 || math.IsNaN(mean) || math.IsInf(mean, 0) {
				return nil, fmt.Errorf("view (%d,%d) flat-field mean must be positive and finite, got %g",
					column, row, mean)
			}
			offset, err := array.ViewSensorOffset(column, row)
			if err != nil {
				return nil, err
			}
			table.Entries = append(table.Entries, GainEntry{
				View:          view,
				SensorOffsetX: offset.X,
				SensorOffsetY: offset.Y,
				FlatMean:      mean,
				Gain:          centerMean / mean,
			})
		}
	}
	return table, nil
}

func extractViewMean(raw *GrayImage, array MicrolensArray, column, row int) (float64, error) {
	view, err := ExtractView(raw, array, column, row)
	if err != nil {
		return 0, err
	}
	return view.Mean(), nil
}

func (t *BrightnessTable) Entry(column, row int) (GainEntry, error) {
	if t == nil {
		return GainEntry{}, errors.New("brightness table is nil")
	}
	if column < 0 || column >= t.Array.Views.Columns || row < 0 || row >= t.Array.Views.Rows {
		return GainEntry{}, fmt.Errorf("view (%d,%d) outside table", column, row)
	}
	index := row*t.Array.Views.Columns + column
	if index < 0 || index >= len(t.Entries) {
		return GainEntry{}, errors.New("brightness table is incomplete")
	}
	return t.Entries[index], nil
}

// CorrectView applies only the fixed per-view gain. Every pixel in a view is
// multiplied by the same value, so ratios between scene radiances are unchanged.
func (t *BrightnessTable) CorrectView(view *GrayImage, column, row int) (*GrayImage, error) {
	if view == nil {
		return nil, errors.New("view image is nil")
	}
	entry, err := t.Entry(column, row)
	if err != nil {
		return nil, err
	}
	if entry.Gain <= 0 || math.IsNaN(entry.Gain) || math.IsInf(entry.Gain, 0) {
		return nil, fmt.Errorf("view (%d,%d) has invalid gain %g", column, row, entry.Gain)
	}
	out, err := NewGray(view.Width, view.Height)
	if err != nil {
		return nil, err
	}
	for i, value := range view.Pix {
		out.Pix[i] = value * entry.Gain
	}
	return out, nil
}
