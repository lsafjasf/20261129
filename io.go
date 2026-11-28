package pcmatch

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func LoadPoints(path string) ([]Point, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	if strings.HasSuffix(strings.ToLower(path), ".ply") {
		return LoadPLY(file)
	}
	return LoadCSV(file)
}

func LoadCSV(reader io.Reader) ([]Point, error) {
	csvReader := csv.NewReader(reader)
	csvReader.FieldsPerRecord = -1
	header, err := csvReader.Read()
	if err != nil {
		return nil, err
	}
	xColumn, yColumn, zColumn, err := coordinateColumns(header)
	if err != nil {
		return nil, err
	}
	points := make([]Point, 0)
	index := 0
	for {
		record, err := csvReader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(record) <= maxInt(xColumn, maxInt(yColumn, zColumn)) {
			return nil, fmt.Errorf("row %d has too few columns", index+2)
		}
		x, err := strconv.ParseFloat(strings.TrimSpace(record[xColumn]), 64)
		if err != nil {
			return nil, fmt.Errorf("row %d x: %w", index+2, err)
		}
		y, err := strconv.ParseFloat(strings.TrimSpace(record[yColumn]), 64)
		if err != nil {
			return nil, fmt.Errorf("row %d y: %w", index+2, err)
		}
		z, err := strconv.ParseFloat(strings.TrimSpace(record[zColumn]), 64)
		if err != nil {
			return nil, fmt.Errorf("row %d z: %w", index+2, err)
		}
		points = append(points, Point{X: x, Y: y, Z: z, Index: index})
		index++
	}
	return points, nil
}

func coordinateColumns(header []string) (int, int, int, error) {
	columns := map[string]int{}
	for idx, name := range header {
		columns[strings.ToLower(strings.TrimSpace(name))] = idx
	}
	x, okX := columns["x"]
	y, okY := columns["y"]
	z, okZ := columns["z"]
	if okX && okY && okZ {
		return x, y, z, nil
	}
	if len(header) >= 3 {
		return 0, 1, 2, nil
	}
	return 0, 0, 0, fmt.Errorf("CSV must contain x,y,z columns")
}

func LoadPLY(reader io.Reader) ([]Point, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != "ply" {
		return nil, fmt.Errorf("invalid PLY header")
	}
	vertexCount := 0
	xColumn, yColumn, zColumn := -1, -1, -1
	propertyIndex := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "end_header" {
			break
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "element" && fields[1] == "vertex" {
			count, err := strconv.Atoi(fields[2])
			if err != nil {
				return nil, fmt.Errorf("invalid PLY vertex count: %w", err)
			}
			vertexCount = count
		}
		if len(fields) >= 3 && fields[0] == "property" {
			switch fields[2] {
			case "x":
				xColumn = propertyIndex
			case "y":
				yColumn = propertyIndex
			case "z":
				zColumn = propertyIndex
			}
			propertyIndex++
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if vertexCount == 0 || xColumn < 0 || yColumn < 0 || zColumn < 0 {
		return nil, fmt.Errorf("PLY must contain vertex x,y,z properties")
	}
	points := make([]Point, 0, vertexCount)
	for idx := 0; idx < vertexCount; idx++ {
		if !scanner.Scan() {
			return nil, fmt.Errorf("PLY ended after %d of %d vertices", idx, vertexCount)
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) <= maxInt(xColumn, maxInt(yColumn, zColumn)) {
			return nil, fmt.Errorf("PLY vertex %d has too few fields", idx)
		}
		x, err := strconv.ParseFloat(fields[xColumn], 64)
		if err != nil {
			return nil, err
		}
		y, err := strconv.ParseFloat(fields[yColumn], 64)
		if err != nil {
			return nil, err
		}
		z, err := strconv.ParseFloat(fields[zColumn], 64)
		if err != nil {
			return nil, err
		}
		points = append(points, Point{X: x, Y: y, Z: z, Index: idx})
	}
	return points, nil
}

func WriteMatches(path string, matches []Match) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	record := []string{
		"prev_index", "curr_index", "status", "distance",
		"prev_x", "prev_y", "prev_z", "curr_x", "curr_y", "curr_z",
		"delta_x", "delta_y", "delta_z",
		"reprojection_error", "reproj_dx", "reproj_dy", "reproj_dz",
	}
	if err := writer.Write(record); err != nil {
		return err
	}
	for _, match := range matches {
		record := []string{
			strconv.Itoa(match.PrevIndex), strconv.Itoa(match.CurrIndex), match.Status,
			formatFloat(match.Distance),
			formatFloat(match.PrevX), formatFloat(match.PrevY), formatFloat(match.PrevZ),
			formatFloat(match.CurrX), formatFloat(match.CurrY), formatFloat(match.CurrZ),
			formatFloat(match.DeltaX), formatFloat(match.DeltaY), formatFloat(match.DeltaZ),
			formatFloat(match.ReprojectionError),
			formatFloat(match.ReprojectionDeltaX), formatFloat(match.ReprojectionDeltaY),
			formatFloat(match.ReprojectionDeltaZ),
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func WriteEvents(path string, events []Event) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{"kind", "index", "x", "y", "z", "pair_hint", "distance"}); err != nil {
		return err
	}
	for _, event := range events {
		record := []string{
			event.Kind, strconv.Itoa(event.Index),
			formatFloat(event.X), formatFloat(event.Y), formatFloat(event.Z),
			strconv.Itoa(event.PairHint), formatFloat(event.Distance),
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func WriteErrorGrid(path string, cells []ErrorCell) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{"grid_x", "grid_y", "min_x", "min_y", "count", "mean_error", "max_error"}); err != nil {
		return err
	}
	for _, cell := range cells {
		record := []string{
			strconv.FormatInt(cell.X, 10), strconv.FormatInt(cell.Y, 10),
			formatFloat(cell.MinX), formatFloat(cell.MinY), strconv.Itoa(cell.Count),
			formatFloat(cell.Mean), formatFloat(cell.Max),
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func WriteSummary(path string, result *Result) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', 6, 64)
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
