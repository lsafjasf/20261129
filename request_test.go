package viewtile

import "testing"

func TestSelectRequestReturnsMinimumActiveSegments(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 2)
	viewport := Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40}
	request, err := SelectRequest(manifest, viewport, 2.5)
	if err != nil {
		t.Fatalf("SelectRequest: %v", err)
	}
	if !equalStrings(request.SelectedTiles, []string{"r01c02", "r01c03"}) {
		t.Fatalf("selected tiles = %v", request.SelectedTiles)
	}
	if len(request.Segments) != 2 {
		t.Fatalf("segments = %+v, want 2", request.Segments)
	}
	for _, segment := range request.Segments {
		if segment.Start != 2 || segment.Duration != 2 {
			t.Fatalf("unexpected segment time: %+v", segment)
		}
	}
	if len(request.MissingSegments) != 0 {
		t.Fatalf("unexpected missing segments: %+v", request.MissingSegments)
	}
}

func TestSelectRequestDeduplicatesSharedURI(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	for i := range manifest.Tiles {
		if manifest.Tiles[i].ID == "r01c02" || manifest.Tiles[i].ID == "r01c03" {
			manifest.Tiles[i].Segments[0].URI = "shared/segment.m4s"
		}
	}
	request, err := SelectRequest(manifest,
		Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40}, 0)
	if err != nil {
		t.Fatalf("SelectRequest: %v", err)
	}
	if len(request.Segments) != 1 {
		t.Fatalf("segments = %+v, want one deduplicated segment", request.Segments)
	}
	if len(request.Segments[0].TileIDs) != 2 {
		t.Fatalf("segment tile IDs = %v, want 2", request.Segments[0].TileIDs)
	}
}

func TestSelectRequestReportsMissingSegment(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	for i := range manifest.Tiles {
		if manifest.Tiles[i].ID == "r01c02" {
			manifest.Tiles[i].Segments = nil
		}
	}
	request, err := SelectRequest(manifest,
		Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40}, 0.5)
	if err != nil {
		t.Fatalf("SelectRequest: %v", err)
	}
	if len(request.MissingSegments) != 1 || request.MissingSegments[0].TileID != "r01c02" {
		t.Fatalf("missing segments = %+v", request.MissingSegments)
	}
}
