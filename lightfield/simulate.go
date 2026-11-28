package lightfield

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
)

// RadianceFunc returns the ideal scene radiance for one lens and one view.
type RadianceFunc func(view ViewCoord, lensColumn, lensRow int) float64

// Simulator renders synthetic microlens raw data with view-dependent
// vignetting, leakage from four adjacent views, and optional read noise.
type Simulator struct {
	Vignetting float64
	Crosstalk  float64
	Noise      float64
	Seed       int64
}

func (s Simulator) Render(array MicrolensArray, radiance RadianceFunc) (*GrayImage, error) {
	if err := array.Validate(); err != nil {
		return nil, err
	}
	if radiance == nil {
		return nil, errors.New("radiance function is nil")
	}
	if s.Vignetting < 0 || s.Vignetting >= 1 {
		return nil, fmt.Errorf("vignetting must be in [0,1), got %g", s.Vignetting)
	}
	if s.Crosstalk < 0 || s.Crosstalk >= 1 {
		return nil, fmt.Errorf("crosstalk must be in [0,1), got %g", s.Crosstalk)
	}
	if s.Noise < 0 {
		return nil, fmt.Errorf("noise must be non-negative, got %g", s.Noise)
	}
	bounds := array.Bounds()
	raw, err := NewGray(bounds.Width, bounds.Height)
	if err != nil {
		return nil, err
	}
	rng := rand.New(rand.NewSource(s.Seed))
	ideal := make([]float64, array.Views.Count())
	observed := make([]float64, array.Views.Count())
	for lensRow := 0; lensRow < array.Rows; lensRow++ {
		for lensColumn := 0; lensColumn < array.Columns; lensColumn++ {
			for viewRow := 0; viewRow < array.Views.Rows; viewRow++ {
				for viewColumn := 0; viewColumn < array.Views.Columns; viewColumn++ {
					view, err := array.Views.Coord(viewColumn, viewRow)
					if err != nil {
						return nil, err
					}
					index := viewRow*array.Views.Columns + viewColumn
					ideal[index] = radiance(view, lensColumn, lensRow)
				}
			}
			s.applyCrosstalk(array.Views, ideal, observed)
			for viewRow := 0; viewRow < array.Views.Rows; viewRow++ {
				for viewColumn := 0; viewColumn < array.Views.Columns; viewColumn++ {
					view, err := array.Views.Coord(viewColumn, viewRow)
					if err != nil {
						return nil, err
					}
					pos, err := array.SamplePosition(lensColumn, lensRow, viewColumn, viewRow)
					if err != nil {
						return nil, err
					}
					index := viewRow*array.Views.Columns + viewColumn
					value := observed[index] * s.vignette(view)
					if s.Noise > 0 {
						value += rng.NormFloat64() * s.Noise
					}
					raw.AddBilinear(pos.X, pos.Y, math.Max(0, value))
				}
			}
		}
	}
	return raw, nil
}

func (s Simulator) applyCrosstalk(grid ViewGrid, ideal, observed []float64) {
	if s.Crosstalk == 0 {
		copy(observed, ideal)
		return
	}
	for row := 0; row < grid.Rows; row++ {
		for column := 0; column < grid.Columns; column++ {
			left := clampIndex(column-1, grid.Columns)
			right := clampIndex(column+1, grid.Columns)
			up := clampIndex(row-1, grid.Rows)
			down := clampIndex(row+1, grid.Rows)
			neighbors := ideal[row*grid.Columns+left] +
				ideal[row*grid.Columns+right] +
				ideal[up*grid.Columns+column] +
				ideal[down*grid.Columns+column]
			index := row*grid.Columns + column
			observed[index] = (1-s.Crosstalk)*ideal[index] + s.Crosstalk*neighbors/4
		}
	}
}

func (s Simulator) vignette(view ViewCoord) float64 {
	radius2 := (view.S*view.S + view.T*view.T) / 2
	factor := 1 - s.Vignetting*radius2
	if factor < 0.01 {
		return 0.01
	}
	return factor
}

func clampIndex(value, size int) int {
	if value < 0 {
		return 0
	}
	if value >= size {
		return size - 1
	}
	return value
}

func (s Simulator) Uniform(array MicrolensArray, level float64) (*GrayImage, error) {
	if level < 0 || math.IsNaN(level) || math.IsInf(level, 0) {
		return nil, fmt.Errorf("uniform level must be non-negative and finite, got %g", level)
	}
	return s.Render(array, func(ViewCoord, int, int) float64 {
		return level
	})
}

// TwoZone returns a diffuse scene with low radiance on the left and high
// radiance on the right, split at normalized lens-column position split.
func (s Simulator) TwoZone(array MicrolensArray, low, high, split float64) (*GrayImage, error) {
	if low < 0 || high < 0 || math.IsNaN(low) || math.IsNaN(high) ||
		math.IsInf(low, 0) || math.IsInf(high, 0) {
		return nil, fmt.Errorf("zone levels must be non-negative and finite, got %g and %g", low, high)
	}
	if split <= 0 || split >= 1 {
		return nil, fmt.Errorf("split must be in (0,1), got %g", split)
	}
	return s.Render(array, func(_ ViewCoord, lensColumn, _ int) float64 {
		position := (float64(lensColumn) + 0.5) / float64(array.Columns)
		if position < split {
			return low
		}
		return high
	})
}
