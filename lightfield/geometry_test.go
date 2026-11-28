package lightfield

import (
	"math"
	"testing"
)

func testArray(t *testing.T) MicrolensArray {
	t.Helper()
	views, err := NewViewGrid(9, 9)
	if err != nil {
		t.Fatal(err)
	}
	array, err := NewMicrolensArray(12, 16, 9, 9, views)
	if err != nil {
		t.Fatal(err)
	}
	return array
}

func TestViewCoordinatesAndSampling(t *testing.T) {
	array := testArray(t)
	center, err := array.Views.Coord(4, 4)
	if err != nil {
		t.Fatal(err)
	}
	if center.U != 0 || center.V != 0 || center.S != 0 || center.T != 0 {
		t.Fatalf("unexpected center coordinates: %+v", center)
	}
	corner, err := array.Views.Coord(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if corner.U != -4 || corner.V != -4 || corner.S != -1 || corner.T != -1 {
		t.Fatalf("unexpected corner coordinates: %+v", corner)
	}

	centerSample, err := array.SamplePosition(0, 0, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	if centerSample != (Vec2{X: 4, Y: 4}) {
		t.Fatalf("center sample = %+v, want (4,4)", centerSample)
	}
	cornerSample, err := array.SamplePosition(0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if cornerSample != (Vec2{X: 0, Y: 0}) {
		t.Fatalf("corner sample = %+v, want (0,0)", cornerSample)
	}
	lastSample, err := array.SamplePosition(15, 11, 8, 8)
	if err != nil {
		t.Fatal(err)
	}
	wantX, wantY := 4.0+15*9+4, 4.0+11*9+4
	if math.Abs(lastSample.X-wantX) > 1e-9 || math.Abs(lastSample.Y-wantY) > 1e-9 {
		t.Fatalf("last sample = %+v, want (%.1f,%.1f)", lastSample, wantX, wantY)
	}

	bounds := array.Bounds()
	if bounds.Width != 144 || bounds.Height != 108 || bounds.MinX != -0.5 || bounds.MinY != -0.5 {
		t.Fatalf("unexpected bounds: %+v", bounds)
	}
}

func TestViewGridRejectsEvenDimensions(t *testing.T) {
	if _, err := NewViewGrid(8, 9); err == nil {
		t.Fatal("expected even view-grid width to be rejected")
	}
	if _, err := NewViewGrid(9, 10); err == nil {
		t.Fatal("expected even view-grid height to be rejected")
	}
}

func TestViewSensorOffset(t *testing.T) {
	array := testArray(t)
	offset, err := array.ViewSensorOffset(8, 4)
	if err != nil {
		t.Fatal(err)
	}
	if offset.X != 4 || offset.Y != 0 {
		t.Fatalf("offset = %+v, want (4,0)", offset)
	}
}
