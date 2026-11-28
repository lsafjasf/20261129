package hrtfinterp

import "math"

// Sample is one HRTF measurement: per-ear complex spectra at a direction.
// L/R are slices over frequency bins and must have equal length.
type Sample struct {
	Azimuth   float64
	Elevation float64
	L         []complex128
	R         []complex128
}

// Table is a small numerical HRTF data table on an az x el grid.
// Azimuths must be sorted and spaced by a constant step; elevations sorted.
type Table struct {
	Azimuths   []float64
	Elevations []float64
	Data       map[GridKey]Sample
	Bins       int
}

// GridKey identifies a sampled direction in the table.
type GridKey struct {
	AzIndex   int
	ElIndex   int
	Azimuth   float64
	Elevation float64
}

// Neighborhood is the four surrounding samples (bilinear stencil).
// At elevation or azimuth boundaries the edge sample is duplicated and the
// corresponding interpolation weight is set to 0, so callers stay uniform.
type Neighborhood struct {
	LoAz, HiAz             Sample
	LoElLoAz, LoElHiAz     Sample
	HiElLoAz, HiElHiAz     Sample
	AzFrac, ElFrac         float64
	AzLo, AzHi, ElLo, ElHi float64
}

func NewTable(azimuths, elevations []float64, samples []Sample) *Table {
	bins := 0
	data := make(map[GridKey]Sample, len(samples))
	for _, s := range samples {
		if bins == 0 {
			bins = len(s.L)
		}
		ai := indexOf(azimuths, s.Azimuth)
		ei := indexOf(elevations, s.Elevation)
		data[GridKey{ai, ei, s.Azimuth, s.Elevation}] = s
	}
	return &Table{
		Azimuths:   append([]float64(nil), azimuths...),
		Elevations: append([]float64(nil), elevations...),
		Data:       data,
		Bins:       bins,
	}
}

func indexOf(vals []float64, v float64) int {
	for i, x := range vals {
		if nearlyEqual(x, v) {
			return i
		}
	}
	return -1
}

func nearlyEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func (t *Table) sampleAt(ai, ei int) Sample {
	az := t.Azimuths[mod(ai, len(t.Azimuths))]
	el := t.Elevations[clamp(ei, 0, len(t.Elevations)-1)]
	return t.Data[GridKey{
		AzIndex:   mod(ai, len(t.Azimuths)),
		ElIndex:   clamp(ei, 0, len(t.Elevations)-1),
		Azimuth:   az,
		Elevation: el,
	}]
}

func mod(a, n int) int { return ((a % n) + n) % n }

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
