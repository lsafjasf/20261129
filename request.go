package viewtile

import (
	"fmt"
	"sort"
)

// ViewportRequest is the minimum set of tile segments needed for one viewport
// at one playback time. Segment needs are deduplicated by URI and time range.
type ViewportRequest struct {
	Viewport        Viewport         `json:"viewport"`
	Time            float64          `json:"time"`
	SelectedTiles   []string         `json:"selected_tiles"`
	Segments        []SegmentNeed    `json:"segments"`
	MissingSegments []MissingSegment `json:"missing_segments,omitempty"`
}

type SegmentNeed struct {
	URI      string   `json:"uri"`
	Start    float64  `json:"start"`
	Duration float64  `json:"duration"`
	TileIDs  []string `json:"tile_ids"`
}

type MissingSegment struct {
	TileID string  `json:"tile_id"`
	Time   float64 `json:"time"`
}

// SelectRequest maps a viewport to intersecting tiles and returns their active
// media segments. It does not fetch media and does not select future segments.
func SelectRequest(m *Manifest, viewport Viewport, at float64) (*ViewportRequest, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if err := viewport.Validate(); err != nil {
		return nil, err
	}
	if !finite(at) || at < 0 {
		return nil, fmt.Errorf("request time must be finite and non-negative")
	}
	if m.Duration > 0 && at >= m.Duration+geometryEpsilon {
		return nil, fmt.Errorf("request time %.3f is outside manifest duration %.3f", at, m.Duration)
	}
	tiles, err := VisibleTiles(m, viewport)
	if err != nil {
		return nil, err
	}

	result := &ViewportRequest{
		Viewport:      viewport,
		Time:          at,
		SelectedTiles: make([]string, 0, len(tiles)),
		Segments:      make([]SegmentNeed, 0, len(tiles)),
	}
	byURI := make(map[string]int)
	for _, tile := range tiles {
		result.SelectedTiles = append(result.SelectedTiles, tile.ID)
		segment, ok := tile.SegmentAt(at)
		if !ok {
			result.MissingSegments = append(result.MissingSegments, MissingSegment{
				TileID: tile.ID,
				Time:   at,
			})
			continue
		}
		key := fmt.Sprintf("%s\x00%.9f\x00%.9f", segment.URI, segment.Start, segment.Duration)
		if index, ok := byURI[key]; ok {
			result.Segments[index].TileIDs = append(result.Segments[index].TileIDs, tile.ID)
			continue
		}
		byURI[key] = len(result.Segments)
		result.Segments = append(result.Segments, SegmentNeed{
			URI:      segment.URI,
			Start:    segment.Start,
			Duration: segment.Duration,
			TileIDs:  []string{tile.ID},
		})
	}
	sort.Slice(result.Segments, func(i, j int) bool {
		return result.Segments[i].URI < result.Segments[j].URI
	})
	return result, nil
}

type TimeRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// SegmentGaps returns gaps in one tile's timeline. Structural overlaps are
// rejected by Validate.
func SegmentGaps(t Tile, duration float64) []TimeRange {
	if duration <= 0 {
		return nil
	}
	segments := append([]Segment(nil), t.Segments...)
	sort.SliceStable(segments, func(i, j int) bool {
		return segments[i].Start < segments[j].Start
	})
	var gaps []TimeRange
	cursor := 0.0
	for _, segment := range segments {
		if segment.Start > cursor+geometryEpsilon {
			gaps = append(gaps, TimeRange{Start: cursor, End: segment.Start})
		}
		if end := segment.Start + segment.Duration; end > cursor {
			cursor = end
		}
	}
	if cursor < duration-geometryEpsilon {
		gaps = append(gaps, TimeRange{Start: cursor, End: duration})
	}
	return gaps
}
