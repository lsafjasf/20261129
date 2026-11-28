package lightfield

import (
	"errors"
	"fmt"
	"math"
)

// ViewGrid describes the sub-aperture sampling grid inside every microlens.
// Dimensions are required to be odd so that one view is the optical axis view.
type ViewGrid struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

// ViewCoord is a view index plus its signed and normalized optical coordinates.
// S and T are in [-1, 1], with (0, 0) at the center view.
type ViewCoord struct {
	Column int     `json:"column"`
	Row    int     `json:"row"`
	U      int     `json:"u"`
	V      int     `json:"v"`
	S      float64 `json:"s"`
	T      float64 `json:"t"`
}

func NewViewGrid(columns, rows int) (ViewGrid, error) {
	g := ViewGrid{Columns: columns, Rows: rows}
	return g, g.Validate()
}

func (g ViewGrid) Validate() error {
	if g.Columns <= 0 || g.Rows <= 0 {
		return errors.New("view grid dimensions must be positive")
	}
	if g.Columns%2 == 0 || g.Rows%2 == 0 {
		return errors.New("view grid dimensions must be odd to define a center view")
	}
	return nil
}

func (g ViewGrid) Count() int {
	return g.Columns * g.Rows
}

func (g ViewGrid) CenterIndex() (column, row int) {
	return g.Columns / 2, g.Rows / 2
}

// Coord returns view coordinates for a column and row in the view grid.
func (g ViewGrid) Coord(column, row int) (ViewCoord, error) {
	if column < 0 || column >= g.Columns || row < 0 || row >= g.Rows {
		return ViewCoord{}, fmt.Errorf("view (%d,%d) outside %dx%d grid", column, row, g.Columns, g.Rows)
	}
	cx, cy := g.CenterIndex()
	u, v := column-cx, row-cy
	s, t := 0.0, 0.0
	if cx > 0 {
		s = float64(u) / float64(cx)
	}
	if cy > 0 {
		t = float64(v) / float64(cy)
	}
	return ViewCoord{Column: column, Row: row, U: u, V: v, S: s, T: t}, nil
}

// CoordOfU returns the view at signed offset (u,v).
func (g ViewGrid) CoordOfU(u, v int) (ViewCoord, error) {
	cx, cy := g.CenterIndex()
	return g.Coord(cx+u, cy+v)
}

type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Bounds struct {
	MinX   float64 `json:"min_x"`
	MinY   float64 `json:"min_y"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
}

// MicrolensArray maps a regular hex-free square microlens grid to sensor
// coordinates. OriginX/OriginY are the sensor coordinates of lens (0,0)'s center.
type MicrolensArray struct {
	Columns int      `json:"columns"`
	Rows    int      `json:"rows"`
	PitchX  float64  `json:"pitch_x"`
	PitchY  float64  `json:"pitch_y"`
	OriginX float64  `json:"origin_x"`
	OriginY float64  `json:"origin_y"`
	Views   ViewGrid `json:"views"`
}

func NewMicrolensArray(rows, columns int, pitchX, pitchY float64, views ViewGrid) (MicrolensArray, error) {
	a := MicrolensArray{
		Columns: columns,
		Rows:    rows,
		PitchX:  pitchX,
		PitchY:  pitchY,
		OriginX: (pitchX - 1) / 2,
		OriginY: (pitchY - 1) / 2,
		Views:   views,
	}
	return a, a.Validate()
}

func (a MicrolensArray) Validate() error {
	if a.Columns <= 0 || a.Rows <= 0 {
		return errors.New("microlens array dimensions must be positive")
	}
	if a.PitchX <= 0 || a.PitchY <= 0 ||
		math.IsNaN(a.PitchX) || math.IsNaN(a.PitchY) ||
		math.IsInf(a.PitchX, 0) || math.IsInf(a.PitchY, 0) {
		return errors.New("microlens pitch must be positive and finite")
	}
	if math.IsNaN(a.OriginX) || math.IsNaN(a.OriginY) ||
		math.IsInf(a.OriginX, 0) || math.IsInf(a.OriginY, 0) {
		return errors.New("microlens origin must be finite")
	}
	return a.Views.Validate()
}

func (a MicrolensArray) LensCenter(column, row int) (Vec2, error) {
	if column < 0 || column >= a.Columns || row < 0 || row >= a.Rows {
		return Vec2{}, fmt.Errorf("microlens (%d,%d) outside %dx%d array", column, row, a.Columns, a.Rows)
	}
	return Vec2{
		X: a.OriginX + float64(column)*a.PitchX,
		Y: a.OriginY + float64(row)*a.PitchY,
	}, nil
}

// SamplePosition maps a sub-aperture view sample inside a microlens footprint
// to a continuous sensor position (pixel centers are integral coordinates).
func (a MicrolensArray) SamplePosition(lensColumn, lensRow, viewColumn, viewRow int) (Vec2, error) {
	center, err := a.LensCenter(lensColumn, lensRow)
	if err != nil {
		return Vec2{}, err
	}
	view, err := a.Views.Coord(viewColumn, viewRow)
	if err != nil {
		return Vec2{}, err
	}
	stepX := a.PitchX / float64(a.Views.Columns)
	stepY := a.PitchY / float64(a.Views.Rows)
	return Vec2{
		X: center.X + float64(view.U)*stepX,
		Y: center.Y + float64(view.V)*stepY,
	}, nil
}

// ViewSensorOffset returns the view sample displacement from its lens center.
func (a MicrolensArray) ViewSensorOffset(viewColumn, viewRow int) (Vec2, error) {
	view, err := a.Views.Coord(viewColumn, viewRow)
	if err != nil {
		return Vec2{}, err
	}
	return Vec2{
		X: float64(view.U) * a.PitchX / float64(a.Views.Columns),
		Y: float64(view.V) * a.PitchY / float64(a.Views.Rows),
	}, nil
}

func (a MicrolensArray) Bounds() Bounds {
	return Bounds{
		MinX:   a.OriginX - a.PitchX/2,
		MinY:   a.OriginY - a.PitchY/2,
		Width:  int(a.PitchX*float64(a.Columns) + 0.5),
		Height: int(a.PitchY*float64(a.Rows) + 0.5),
	}
}
