package volcal

import (
	"os"
	"testing"
)

func TestBundledExamples(t *testing.T) {
	for _, tc := range []struct {
		path string
		cams int
	}{
		{"examples/known_layout.json", 2},
		{"examples/relative_only.json", 3},
	} {
		data, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		res, err := SolveJSON(data)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		if res.Summary.CameraCount != tc.cams || res.Summary.Calibrated != tc.cams {
			t.Fatalf("%s: summary=%+v queue=%+v", tc.path, res.Summary, res.ManualQueue)
		}
		if res.Scale.Status != "resolved" {
			t.Fatalf("%s: scale=%+v", tc.path, res.Scale)
		}
	}
}
