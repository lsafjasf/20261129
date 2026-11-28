package pcmatch

import "testing"

func TestRejectsOversizedNeighborhood(t *testing.T) {
	params := testParameters()
	params.TeleportRadius = 10
	_, err := MatchFrames([]Point{{X: 0, Y: 0, Z: 0}}, []Point{{X: 1, Y: 0, Z: 0}}, params)
	if err == nil {
		t.Fatal("expected oversized neighborhood to be rejected")
	}
}

func TestRejectsThresholdOutsideSearchRadius(t *testing.T) {
	params := testParameters()
	params.TeleportThreshold = params.TeleportRadius + 0.1
	_, err := MatchFrames(nil, nil, params)
	if err == nil {
		t.Fatal("expected threshold outside search radius to be rejected")
	}
}

func TestRejectsInvalidHeatmapCell(t *testing.T) {
	if err := WriteErrorHeatmap(t.TempDir()+"/heatmap.png", nil, 0); err == nil {
		t.Fatal("expected non-positive heatmap cell to be rejected")
	}
}

func TestRejectsOversizedHeatmapSpan(t *testing.T) {
	cells := []ErrorCell{
		{X: 0, Y: 0, Mean: 1},
		{X: 600, Y: 0, Mean: 1},
	}
	if err := WriteErrorHeatmap(t.TempDir()+"/heatmap.png", cells, 1); err == nil {
		t.Fatal("expected oversized heatmap span to be rejected")
	}
}
