package lightfield

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
)

func SaveBrightnessTableJSON(path string, table *BrightnessTable) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(table); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func LoadBrightnessTableJSON(path string) (*BrightnessTable, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var table BrightnessTable
	if err := json.NewDecoder(file).Decode(&table); err != nil {
		return nil, fmt.Errorf("decode brightness table: %w", err)
	}
	if err := table.Array.Validate(); err != nil {
		return nil, fmt.Errorf("invalid microlens array in brightness table: %w", err)
	}
	if len(table.Entries) != table.Array.Views.Count() {
		return nil, fmt.Errorf("brightness table has %d entries, want %d",
			len(table.Entries), table.Array.Views.Count())
	}
	for index, entry := range table.Entries {
		wantColumn := index % table.Array.Views.Columns
		wantRow := index / table.Array.Views.Columns
		if entry.View.Column != wantColumn || entry.View.Row != wantRow {
			return nil, fmt.Errorf("brightness table entry %d is for view (%d,%d), want (%d,%d)",
				index, entry.View.Column, entry.View.Row, wantColumn, wantRow)
		}
		if entry.Gain <= 0 || math.IsNaN(entry.Gain) || math.IsInf(entry.Gain, 0) {
			return nil, fmt.Errorf("brightness table entry %d has invalid gain %g", index, entry.Gain)
		}
	}
	return &table, nil
}

func SaveBrightnessTableCSV(path string, table *BrightnessTable) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	header := []string{
		"view_row", "view_col", "u", "v", "s", "t",
		"sensor_dx_px", "sensor_dy_px", "flat_mean", "gain",
	}
	if err := writer.Write(header); err != nil {
		return err
	}
	for _, entry := range table.Entries {
		record := []string{
			strconv.Itoa(entry.View.Row),
			strconv.Itoa(entry.View.Column),
			strconv.Itoa(entry.View.U),
			strconv.Itoa(entry.View.V),
			formatFloat(entry.View.S, 8),
			formatFloat(entry.View.T, 8),
			formatFloat(entry.SensorOffsetX, 8),
			formatFloat(entry.SensorOffsetY, 8),
			formatFloat(entry.FlatMean, 10),
			formatFloat(entry.Gain, 10),
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	return writer.Error()
}

func SaveViewCoordinatesCSV(path string, array MicrolensArray) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{
		"view_row", "view_col", "u", "v", "s", "t", "sensor_dx_px", "sensor_dy_px",
	}); err != nil {
		return err
	}
	for row := 0; row < array.Views.Rows; row++ {
		for column := 0; column < array.Views.Columns; column++ {
			view, err := array.Views.Coord(column, row)
			if err != nil {
				return err
			}
			offset, err := array.ViewSensorOffset(column, row)
			if err != nil {
				return err
			}
			record := []string{
				strconv.Itoa(view.Row),
				strconv.Itoa(view.Column),
				strconv.Itoa(view.U),
				strconv.Itoa(view.V),
				formatFloat(view.S, 8),
				formatFloat(view.T, 8),
				formatFloat(offset.X, 8),
				formatFloat(offset.Y, 8),
			}
			if err := writer.Write(record); err != nil {
				return err
			}
		}
	}
	return writer.Error()
}

func SaveMicrolensArrayCSV(path string, array MicrolensArray) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{
		"lens_row", "lens_col", "center_x_px", "center_y_px",
		"left_px", "top_px", "right_px", "bottom_px",
	}); err != nil {
		return err
	}
	halfX, halfY := array.PitchX/2, array.PitchY/2
	for row := 0; row < array.Rows; row++ {
		for column := 0; column < array.Columns; column++ {
			center, err := array.LensCenter(column, row)
			if err != nil {
				return err
			}
			record := []string{
				strconv.Itoa(row),
				strconv.Itoa(column),
				formatFloat(center.X, 6),
				formatFloat(center.Y, 6),
				formatFloat(center.X-halfX, 6),
				formatFloat(center.Y-halfY, 6),
				formatFloat(center.X+halfX, 6),
				formatFloat(center.Y+halfY, 6),
			}
			if err := writer.Write(record); err != nil {
				return err
			}
		}
	}
	return writer.Error()
}

func formatFloat(value float64, digits int) string {
	return strconv.FormatFloat(value, 'f', digits, 64)
}
