package pcmatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCSV(t *testing.T) {
	points, err := LoadCSV(strings.NewReader("id,x,y,z\n0,1,2,3\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].X != 1 || points[0].Y != 2 || points[0].Z != 3 {
		t.Fatalf("unexpected points: %#v", points)
	}
}

func TestLoadPLY(t *testing.T) {
	content := strings.NewReader(strings.Join([]string{
		"ply",
		"format ascii 1.0",
		"element vertex 1",
		"property float x",
		"property float y",
		"property float z",
		"end_header",
		"1 2 3",
		"",
	}, "\n"))
	points, err := LoadPLY(content)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].Index != 0 || points[0].Z != 3 {
		t.Fatalf("unexpected points: %#v", points)
	}
}

func TestWritersAndHeatmap(t *testing.T) {
	dir := t.TempDir()
	result := &Result{
		Matches: []Match{{
			PrevIndex:         0,
			CurrIndex:         1,
			Status:            StatusStable,
			CurrX:             0.1,
			CurrY:             0.2,
			ReprojectionError: 0.3,
		}},
		Events: []Event{{
			Kind:  EventAppeared,
			Index: 2,
		}},
		ErrorGrid: []ErrorCell{{
			X:     1,
			Y:     2,
			MinX:  0.1,
			MinY:  0.2,
			Count: 1,
			Mean:  0.3,
			Max:   0.3,
		}},
	}
	if err := WriteMatches(filepath.Join(dir, "matches.csv"), result.Matches); err != nil {
		t.Fatal(err)
	}
	if err := WriteEvents(filepath.Join(dir, "events.csv"), result.Events); err != nil {
		t.Fatal(err)
	}
	if err := WriteErrorGrid(filepath.Join(dir, "grid.csv"), result.ErrorGrid); err != nil {
		t.Fatal(err)
	}
	if err := WriteSummary(filepath.Join(dir, "summary.json"), result); err != nil {
		t.Fatal(err)
	}
	if err := WriteErrorHeatmap(filepath.Join(dir, "heatmap.png"), result.ErrorGrid, 0.1); err != nil {
		t.Fatal(err)
	}
	pngInfo, err := os.Stat(filepath.Join(dir, "heatmap.png"))
	if err != nil {
		t.Fatal(err)
	}
	if pngInfo.Size() == 0 {
		t.Fatal("heatmap is empty")
	}
}

func TestEmptyHeatmap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.png")
	if err := WriteErrorHeatmap(path, nil, 0.1); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("empty heatmap was not written")
	}
}
