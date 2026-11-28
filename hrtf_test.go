package hrtfinterp

import (
	"math"
	"math/cmplx"
	"testing"
)

const eps = 1e-10

func sampleAt(az, el float64, l, r complex128) Sample {
	return Sample{Azimuth: az, Elevation: el, L: []complex128{l}, R: []complex128{r}}
}

func tinyTable() *Table {
	az := []float64{0, 90, 180, 270}
	el := []float64{-45, 45}
	samples := []Sample{
		sampleAt(0, -45, 1+0i, 1+0i),
		sampleAt(90, -45, 1+0i, 1+0i),
		sampleAt(180, -45, 1+0i, 1+0i),
		sampleAt(270, -45, 1+0i, 1+0i),
		sampleAt(0, 45, 2+0i, 2+0i),
		sampleAt(90, 45, 2+0i, 2+0i),
		sampleAt(180, 45, 2+0i, 2+0i),
		sampleAt(270, 45, 2+0i, 2+0i),
	}
	return NewTable(az, el, samples)
}

func TestNeighborhoodAzimuthWrap(t *testing.T) {
	table := tinyTable()
	n := table.Neighborhood(315, 0)
	if n.AzLo != 270 || n.AzHi != 0 {
		t.Fatalf("expected wrap neighbors 270->0, got %v->%v", n.AzLo, n.AzHi)
	}
	if math.Abs(n.AzFrac-0.5) > eps {
		t.Fatalf("expected wrap frac 0.5, got %v", n.AzFrac)
	}
	if math.Abs(n.ElFrac-0.5) > eps {
		t.Fatalf("expected elevation frac 0.5, got %v", n.ElFrac)
	}
}

func TestNeighborhoodElevationClamp(t *testing.T) {
	table := tinyTable()
	for _, request := range []float64{90, 100} {
		n := table.Neighborhood(45, request)
		if n.ElLo != 45 || n.ElHi != 45 || n.ElFrac != 0 {
			t.Fatalf("el=%v: expected clamped edge row, got %+v", request, n)
		}
		l, _ := n.Interpolate(Linear)
		if math.Abs(cmplx.Abs(l[0])-2) > eps {
			t.Fatalf("el=%v: expected edge magnitude 2, got %v", request, l[0])
		}
	}

	n := table.Neighborhood(45, -100)
	if n.ElLo != -45 || n.ElFrac != 0 {
		t.Fatalf("expected low-edge clamp, got %+v", n)
	}
	l, _ := n.Interpolate(Linear)
	if math.Abs(cmplx.Abs(l[0])-1) > eps {
		t.Fatalf("expected low-edge magnitude 1, got %v", l[0])
	}
}

func TestGridPointsReturnAnchors(t *testing.T) {
	table := tinyTable()
	for _, s := range []struct{ az, el float64 }{
		{0, -45}, {90, 45}, {270, 45},
	} {
		n := table.Neighborhood(s.az, s.el)
		l, r := n.Interpolate(Linear)
		want := table.Data[GridKey{
			AzIndex:   indexOf(table.Azimuths, s.az),
			ElIndex:   indexOf(table.Elevations, s.el),
			Azimuth:   s.az,
			Elevation: s.el,
		}]
		if l[0] != want.L[0] || r[0] != want.R[0] {
			t.Fatalf("az=%v el=%v: anchor mismatch got %v/%v want %v/%v",
				s.az, s.el, l[0], r[0], want.L[0], want.R[0])
		}
	}
}
