package pcmatch

import (
	"math"
	"testing"
)

func testParameters() Parameters {
	return Parameters{
		VoxelSize:         0.1,
		MatchRadius:       0.08,
		TeleportThreshold: 0.25,
		TeleportRadius:    0.5,
		SampleSize:        0,
		SampleSeed:        7,
		HeatmapCell:       0.1,
	}
}

func TestMatchFramesClassifiesEvents(t *testing.T) {
	prev := []Point{
		{X: 0, Y: 0, Z: 0, Index: 0},
		{X: 1, Y: 1, Z: 1, Index: 1},
		{X: 2, Y: 2, Z: 2, Index: 2},
	}
	curr := []Point{
		{X: 0.01, Y: 0, Z: 0, Index: 0},
		{X: 1.4, Y: 1, Z: 1, Index: 1},
		{X: 3, Y: 3, Z: 3, Index: 2},
	}

	result, err := MatchFrames(prev, curr, testParameters())
	if err != nil {
		t.Fatal(err)
	}
	if result.Statistics.StableMatches != 1 {
		t.Fatalf("stable matches = %d, want 1", result.Statistics.StableMatches)
	}
	if result.Statistics.TeleportMatches != 1 {
		t.Fatalf("teleport matches = %d, want 1", result.Statistics.TeleportMatches)
	}
	if result.Statistics.Appeared != 1 {
		t.Fatalf("appeared = %d, want 1", result.Statistics.Appeared)
	}
	if result.Statistics.Disappeared != 1 {
		t.Fatalf("disappeared = %d, want 1", result.Statistics.Disappeared)
	}

	kinds := map[string]int{}
	for _, event := range result.Events {
		kinds[event.Kind]++
	}
	if kinds[EventAppeared] != 1 || kinds[EventDisappeared] != 1 || kinds[EventTeleport] != 1 {
		t.Fatalf("event counts = %#v", kinds)
	}
}

func TestMatchFramesIsOneToOne(t *testing.T) {
	prev := []Point{
		{X: 0, Y: 0, Z: 0, Index: 0},
		{X: 0.02, Y: 0, Z: 0, Index: 1},
	}
	curr := []Point{
		{X: 0.01, Y: 0, Z: 0, Index: 0},
	}
	result, err := MatchFrames(prev, curr, testParameters())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 {
		t.Fatalf("matches = %d, want one", len(result.Matches))
	}
	if result.Matches[0].PrevIndex != 0 {
		t.Fatalf("matched previous index = %d, want nearest index 0", result.Matches[0].PrevIndex)
	}
	if result.Statistics.Disappeared != 1 {
		t.Fatalf("disappeared = %d, want 1", result.Statistics.Disappeared)
	}
}

func TestReprojectionRemovesCoherentLocalMotion(t *testing.T) {
	prev := []Point{
		{X: 0, Y: 0, Z: 0, Index: 0},
		{X: 0.05, Y: 0, Z: 0, Index: 1},
	}
	curr := []Point{
		{X: 0.1, Y: 0, Z: 0, Index: 0},
		{X: 0.15, Y: 0, Z: 0, Index: 1},
	}
	result, err := MatchFrames(prev, curr, testParameters())
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range result.Matches {
		if match.ReprojectionError > 1e-12 {
			t.Fatalf("reprojection error = %f, want near zero for coherent motion", match.ReprojectionError)
		}
	}
}

func TestSamplingIsDeterministicAndOrderIndependent(t *testing.T) {
	params := testParameters()
	params.SampleSize = 3
	points := []Point{
		{X: 0, Y: 0, Z: 0, Index: 0},
		{X: 1, Y: 0, Z: 0, Index: 1},
		{X: 2, Y: 0, Z: 0, Index: 2},
		{X: 3, Y: 0, Z: 0, Index: 3},
		{X: 4, Y: 0, Z: 0, Index: 4},
	}
	first := SamplePoints(points, params.VoxelSize, params.SampleSize, params.SampleSeed)
	reversed := []Point{
		points[4], points[3], points[2], points[1], points[0],
	}
	second := SamplePoints(reversed, params.VoxelSize, params.SampleSize, params.SampleSeed)
	if len(first) != params.SampleSize || len(second) != params.SampleSize {
		t.Fatalf("sample lengths = %d and %d", len(first), len(second))
	}
	for idx := range first {
		if first[idx] != second[idx] {
			t.Fatalf("sample mismatch at %d: %#v != %#v", idx, first[idx], second[idx])
		}
	}
	again := SamplePoints(points, params.VoxelSize, params.SampleSize, params.SampleSeed)
	for idx := range first {
		if first[idx] != again[idx] {
			t.Fatalf("sample is not reproducible at %d", idx)
		}
	}
}

func TestErrorGridUsesCurrentXYPosition(t *testing.T) {
	matches := []Match{{
		CurrX:             0.21,
		CurrY:             0.39,
		ReprojectionError: 0.4,
	}}
	cells := BuildErrorGrid(matches, 0.1)
	if len(cells) != 1 {
		t.Fatalf("cells = %d, want 1", len(cells))
	}
	if cells[0].X != 2 || cells[0].Y != 3 {
		t.Fatalf("cell = (%d,%d), want (2,3)", cells[0].X, cells[0].Y)
	}
	if math.Abs(cells[0].Mean-0.4) > 1e-12 {
		t.Fatalf("mean = %f, want 0.4", cells[0].Mean)
	}
}
