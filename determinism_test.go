package pcmatch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResultOutputsAreReproducible(t *testing.T) {
	prev := []Point{
		{X: 0, Y: 0, Z: 0, Index: 0},
		{X: 1, Y: 0, Z: 0, Index: 1},
		{X: 2, Y: 0, Z: 0, Index: 2},
	}
	curr := []Point{
		{X: 0.01, Y: 0, Z: 0, Index: 0},
		{X: 1.4, Y: 0, Z: 0, Index: 1},
		{X: 3, Y: 0, Z: 0, Index: 2},
	}
	params := testParameters()
	first, err := MatchFrames(prev, curr, params)
	if err != nil {
		t.Fatal(err)
	}
	second, err := MatchFrames(prev, curr, params)
	if err != nil {
		t.Fatal(err)
	}

	firstDir := filepath.Join(t.TempDir(), "first")
	secondDir := filepath.Join(t.TempDir(), "second")
	if err := os.Mkdir(firstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(secondDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeResult := func(dir string, result *Result) error {
		if err := WriteMatches(filepath.Join(dir, "matches.csv"), result.Matches); err != nil {
			return err
		}
		if err := WriteEvents(filepath.Join(dir, "events.csv"), result.Events); err != nil {
			return err
		}
		if err := WriteErrorGrid(filepath.Join(dir, "grid.csv"), result.ErrorGrid); err != nil {
			return err
		}
		return nil
	}
	if err := writeResult(firstDir, first); err != nil {
		t.Fatal(err)
	}
	if err := writeResult(secondDir, second); err != nil {
		t.Fatal(err)
	}
	files := []string{"matches.csv", "events.csv", "grid.csv"}
	for _, name := range files {
		left, err := os.ReadFile(filepath.Join(firstDir, name))
		if err != nil {
			t.Fatal(err)
		}
		right, err := os.ReadFile(filepath.Join(secondDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(left) != string(right) {
			t.Fatalf("%s is not reproducible", name)
		}
	}
}
