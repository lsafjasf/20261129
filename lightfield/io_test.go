package lightfield

import (
	"math"
	"path/filepath"
	"testing"
)

func TestBrightnessTableJSONRoundTrip(t *testing.T) {
	_, table := calibratedFixture(t)
	path := filepath.Join(t.TempDir(), "table.json")
	if err := SaveBrightnessTableJSON(path, table); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadBrightnessTableJSON(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Entries) != len(table.Entries) {
		t.Fatalf("loaded %d entries, want %d", len(loaded.Entries), len(table.Entries))
	}
	got, err := loaded.Entry(0, 4)
	if err != nil {
		t.Fatal(err)
	}
	want, err := table.Entry(0, 4)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got.Gain-want.Gain) > 1e-12 {
		t.Fatalf("loaded gain = %.12f, want %.12f", got.Gain, want.Gain)
	}
}

func TestGrayPNGRoundTrip(t *testing.T) {
	im, err := NewGray(3, 2)
	if err != nil {
		t.Fatal(err)
	}
	values := []float64{0, 0.25, 0.5, 0.75, 1, 0.4}
	copy(im.Pix, values)
	path := filepath.Join(t.TempDir(), "gray.png")
	if err := WriteGrayPNG(path, im); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadGrayPNG(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Width != im.Width || loaded.Height != im.Height {
		t.Fatalf("loaded dimensions %dx%d, want %dx%d", loaded.Width, loaded.Height, im.Width, im.Height)
	}
	for i, want := range values {
		if math.Abs(loaded.Pix[i]-want) > 1.0/65535 {
			t.Fatalf("pixel %d = %.8f, want %.8f", i, loaded.Pix[i], want)
		}
	}
}
