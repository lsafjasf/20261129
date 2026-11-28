package pcmatch

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func WriteErrorHeatmap(path string, cells []ErrorCell, cellSize float64) error {
	if cellSize <= 0 {
		return fmt.Errorf("heatmap cell size must be positive")
	}
	bounds := heatmapBounds(cells)
	columns := int(bounds.maxX-bounds.minX) + 1
	rows := int(bounds.maxY-bounds.minY) + 1
	if len(cells) == 0 {
		columns, rows = 1, 1
	}
	if bounds.maxX-bounds.minX > 511 || bounds.maxY-bounds.minY > 511 {
		return fmt.Errorf("heatmap grid is %dx%d; increase heatmap-cell", columns, rows)
	}
	scale := 12
	colorBarWidth := 36
	margin := 8
	plotWidth := columns * scale
	plotHeight := rows * scale
	width := plotWidth + colorBarWidth + margin*3
	height := plotHeight + margin*2
	if width < 160 {
		width = 160
	}
	if height < 160 {
		height = 160
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fill(img, color.RGBA{R: 248, G: 248, B: 248, A: 255})
	values := make(map[[2]int64]float64, len(cells))
	maxError := 0.0
	for _, cell := range cells {
		values[[2]int64{cell.X, cell.Y}] = cell.Mean
		if cell.Mean > maxError {
			maxError = cell.Mean
		}
	}
	if maxError == 0 {
		maxError = 1
	}

	for y := 0; y < rows; y++ {
		for x := 0; x < columns; x++ {
			key := [2]int64{bounds.minX + int64(x), bounds.minY + int64(y)}
			value, ok := values[key]
			if !ok {
				continue
			}
			rectX := margin + x*scale
			rectY := margin + (rows-y-1)*scale
			fillRect(img, rectX, rectY, scale, scale, heatColor(value/maxError))
		}
	}

	barX := margin + columns*scale + margin
	barY := margin
	barHeight := plotHeight
	if barHeight < 120 {
		barHeight = 120
	}
	for y := 0; y < barHeight; y++ {
		t := 1 - float64(y)/float64(barHeight-1)
		fillRect(img, barX, barY+y, 16, 1, heatColor(t))
	}

	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		return err
	}
	return file.Close()
}

type heatmapBoundsValue struct {
	minX int64
	maxX int64
	minY int64
	maxY int64
}

func heatmapBounds(cells []ErrorCell) heatmapBoundsValue {
	if len(cells) == 0 {
		return heatmapBoundsValue{}
	}
	bounds := heatmapBoundsValue{
		minX: cells[0].X,
		maxX: cells[0].X,
		minY: cells[0].Y,
		maxY: cells[0].Y,
	}
	for _, cell := range cells[1:] {
		if cell.X < bounds.minX {
			bounds.minX = cell.X
		}
		if cell.X > bounds.maxX {
			bounds.maxX = cell.X
		}
		if cell.Y < bounds.minY {
			bounds.minY = cell.Y
		}
		if cell.Y > bounds.maxY {
			bounds.maxY = cell.Y
		}
	}
	return bounds
}

func heatColor(value float64) color.RGBA {
	value = math.Max(0, math.Min(1, value))
	stops := []struct {
		position float64
		color    [3]float64
	}{
		{0, [3]float64{33, 102, 172}},
		{0.35, [3]float64{67, 181, 190}},
		{0.65, [3]float64{232, 208, 98}},
		{1, [3]float64{214, 47, 47}},
	}
	for idx := 1; idx < len(stops); idx++ {
		if value <= stops[idx].position {
			left := stops[idx-1]
			right := stops[idx]
			fraction := (value - left.position) / (right.position - left.position)
			return color.RGBA{
				R: uint8(math.Round(interpolate(left.color[0], right.color[0], fraction))),
				G: uint8(math.Round(interpolate(left.color[1], right.color[1], fraction))),
				B: uint8(math.Round(interpolate(left.color[2], right.color[2], fraction))),
				A: 255,
			}
		}
	}
	return color.RGBA{R: 214, G: 47, B: 47, A: 255}
}

func interpolate(left, right, fraction float64) float64 {
	return left + (right-left)*fraction
}

func fill(img *image.RGBA, fillColor color.Color) {
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			img.Set(x, y, fillColor)
		}
	}
}

func fillRect(img *image.RGBA, x, y, width, height int, fillColor color.Color) {
	for row := y; row < y+height; row++ {
		for column := x; column < x+width; column++ {
			img.Set(column, row, fillColor)
		}
	}
}
