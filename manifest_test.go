package viewtile

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratedManifestCoverage(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 2)
	if err := manifest.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	report, err := AnalyzeCoverage(manifest)
	if err != nil {
		t.Fatalf("AnalyzeCoverage: %v", err)
	}
	if report.Coverage != 1 {
		t.Fatalf("coverage = %.6f, want 1", report.Coverage)
	}
	if len(report.Missing) != 0 || len(report.Overlaps) != 0 {
		t.Fatalf("unexpected gaps/overlaps: %+v", report)
	}
	for _, tile := range manifest.Tiles {
		if gaps := SegmentGaps(tile, manifest.Duration); len(gaps) != 0 {
			t.Fatalf("tile %s segment gaps: %v", tile.ID, gaps)
		}
	}
}

func TestCoverageFindsGapAndOverlap(t *testing.T) {
	base := makeGridManifest(6, 3, 360, 180, 4, 4)

	withGap := *base
	withGap.Tiles = append([]Tile(nil), base.Tiles...)
	withGap.Tiles = withGap.Tiles[1:]
	gapReport, err := AnalyzeCoverage(&withGap)
	if err != nil {
		t.Fatalf("AnalyzeCoverage gap: %v", err)
	}
	if len(gapReport.Missing) != 1 {
		t.Fatalf("missing rectangles = %d, want 1: %+v", len(gapReport.Missing), gapReport.Missing)
	}
	if got, want := gapReport.Missing[0].Area(), int64(60*60); got != want {
		t.Fatalf("missing area = %d, want %d", got, want)
	}

	withOverlap := *base
	withOverlap.Tiles = append([]Tile(nil), base.Tiles...)
	withOverlap.Tiles[3].X--
	withOverlap.Tiles[3].Width += 2
	overlapReport, err := AnalyzeCoverage(&withOverlap)
	if err != nil {
		t.Fatalf("AnalyzeCoverage overlap: %v", err)
	}
	if len(overlapReport.Missing) != 0 {
		t.Fatalf("unexpected missing cells: %+v", overlapReport.Missing)
	}
	var overlapArea int64
	for _, overlap := range overlapReport.Overlaps {
		overlapArea += overlap.Area()
	}
	if overlapArea != 2*60 {
		t.Fatalf("overlap area = %d, want %d: %+v", overlapArea, 2*60, overlapReport.Overlaps)
	}
}

func TestGeneratedManifestRoundTrip(t *testing.T) {
	manifest := makeGridManifest(4, 2, 360, 180, 3, 3)
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(loaded.Tiles) != len(manifest.Tiles) || loaded.Width != manifest.Width {
		t.Fatalf("round trip changed manifest: %+v", loaded)
	}
}

func makeGridManifest(cols, rows, width, height int, duration, segmentDuration float64) *Manifest {
	if width%cols != 0 || height%rows != 0 {
		panic("grid dimensions must divide source")
	}
	manifest := &Manifest{
		Version:    Version,
		Projection: ProjectionEquirectangular,
		Width:      width,
		Height:     height,
		Duration:   duration,
	}
	tileWidth := width / cols
	tileHeight := height / rows
	for row := 0; row < rows; row++ {
		for col := 0; col < cols; col++ {
			id := fmt.Sprintf("r%02dc%02d", row, col)
			tile := Tile{
				ID:     id,
				X:      col * tileWidth,
				Y:      row * tileHeight,
				Width:  tileWidth,
				Height: tileHeight,
			}
			for start := 0.0; start < duration-1e-9; start += segmentDuration {
				length := math.Min(segmentDuration, duration-start)
				tile.Segments = append(tile.Segments, Segment{
					Start:    start,
					Duration: length,
					URI:      fmt.Sprintf("%s/%03d.m4s", id, int(start/segmentDuration)),
				})
			}
			manifest.Tiles = append(manifest.Tiles, tile)
		}
	}
	return manifest
}
