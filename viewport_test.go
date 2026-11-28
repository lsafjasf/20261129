package viewtile

import (
	"math/rand"
	"testing"
)

func TestVisibleTilesMapsYawPitchFOV(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	tests := []struct {
		name     string
		viewport Viewport
		want     []string
	}{
		{
			name:     "center crosses prime meridian",
			viewport: Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40},
			want:     []string{"r01c02", "r01c03"},
		},
		{
			name:     "single tile",
			viewport: Viewport{Yaw: 30, Pitch: 0, HFOV: 40, VFOV: 30},
			want:     []string{"r01c03"},
		},
		{
			name:     "seam centered",
			viewport: Viewport{Yaw: 60, Pitch: 0, HFOV: 20, VFOV: 20},
			want:     []string{"r01c03", "r01c04"},
		},
		{
			name:     "southwest four tiles",
			viewport: Viewport{Yaw: -120, Pitch: -40, HFOV: 80, VFOV: 50},
			want:     []string{"r01c00", "r01c01", "r02c00", "r02c01", "r02c02", "r02c05"},
		},
		{
			name:     "wraps across dateline",
			viewport: Viewport{Yaw: 179, Pitch: 0, HFOV: 20, VFOV: 20},
			want:     []string{"r01c00", "r01c05"},
		},
		{
			name:     "crosses latitude seam",
			viewport: Viewport{Yaw: 0, Pitch: 30, HFOV: 40, VFOV: 80},
			want:     []string{"r00c02", "r00c03", "r01c02", "r01c03"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := VisibleTiles(manifest, test.viewport)
			if err != nil {
				t.Fatalf("VisibleTiles: %v", err)
			}
			ids := make([]string, len(got))
			for i, tile := range got {
				ids[i] = tile.ID
			}
			if !equalStrings(ids, test.want) {
				t.Fatalf("tiles = %v, want %v", ids, test.want)
			}
		})
	}
}

func TestVisibleTilesContainsAllSampledHits(t *testing.T) {
	manifest := makeGridManifest(8, 4, 360, 180, 2, 2)
	random := rand.New(rand.NewSource(42))
	for i := 0; i < 100; i++ {
		viewport := Viewport{
			Yaw:   -180 + random.Float64()*360,
			Pitch: -85 + random.Float64()*170,
			HFOV:  10 + random.Float64()*150,
			VFOV:  10 + random.Float64()*150,
		}
		selected, err := VisibleTiles(manifest, viewport)
		if err != nil {
			t.Fatalf("VisibleTiles case %d: %v", i, err)
		}
		selectedIDs := make(map[string]bool, len(selected))
		for _, tile := range selected {
			selectedIDs[tile.ID] = true
		}
		for sy := -1.0; sy <= 1.0001; sy += 0.125 {
			for sx := -1.0; sx <= 1.0001; sx += 0.125 {
				direction := viewport.DirectionAt(sx, sy)
				for _, tile := range manifest.Tiles {
					if manifest.tileAngles(tile).contains(direction) && !selectedIDs[tile.ID] {
						t.Fatalf("case %d viewport %+v: ray (%v,%v) hits %s but it was not selected",
							i, viewport, sx, sy, tile.ID)
					}
				}
			}
		}
	}
}

func TestAuditViewportFindsHole(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	manifest.Tiles = append(manifest.Tiles[:8], manifest.Tiles[9:]...)
	audit, err := AuditViewport(manifest, Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40}, 65)
	if err != nil {
		t.Fatalf("AuditViewport: %v", err)
	}
	if audit.Missing == 0 {
		t.Fatalf("expected missing samples, got %+v", audit)
	}
	if audit.Coverage >= 1 {
		t.Fatalf("coverage = %.4f, want less than 1", audit.Coverage)
	}
}

func TestAuditViewportDoesNotCountSeamAsOverlap(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	audit, err := AuditViewport(manifest, Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40}, 65)
	if err != nil {
		t.Fatalf("AuditViewport: %v", err)
	}
	if audit.Missing != 0 || audit.Overlap != 0 {
		t.Fatalf("seam audit = %+v, want no gaps or overlaps", audit)
	}
}

func TestAuditViewportTilesFindsSelectionMiss(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	audit, err := AuditViewportTiles(
		manifest,
		Viewport{Yaw: 0, Pitch: 0, HFOV: 60, VFOV: 40},
		[]string{"r01c02"},
		65,
	)
	if err != nil {
		t.Fatalf("AuditViewportTiles: %v", err)
	}
	if audit.Missing == 0 {
		t.Fatalf("expected missing samples when half the viewport is omitted: %+v", audit)
	}
}

func TestPoleViewportSelectionCoversSamples(t *testing.T) {
	manifest := makeGridManifest(6, 3, 360, 180, 4, 4)
	viewport := Viewport{Yaw: 0, Pitch: 89, HFOV: 120, VFOV: 80}
	selected, err := VisibleTiles(manifest, viewport)
	if err != nil {
		t.Fatalf("VisibleTiles: %v", err)
	}
	ids := make([]string, len(selected))
	selectedSet := make(map[string]bool, len(selected))
	for i, tile := range selected {
		ids[i] = tile.ID
		selectedSet[tile.ID] = true
	}
	audit, err := AuditViewportTiles(manifest, viewport, ids, 129)
	if err != nil {
		t.Fatalf("AuditViewportTiles: %v", err)
	}
	if audit.Missing != 0 {
		t.Fatalf("pole viewport selection missed rays: %+v", audit)
	}
	for sy := -1.0; sy <= 1.0001; sy += 0.1 {
		for sx := -1.0; sx <= 1.0001; sx += 0.1 {
			dir := viewport.DirectionAt(sx, sy)
			for _, tile := range manifest.Tiles {
				if manifest.tileAngles(tile).contains(dir) && !selectedSet[tile.ID] {
					t.Fatalf("pole ray (%v,%v) hits unselected tile %s", sx, sy, tile.ID)
				}
			}
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
