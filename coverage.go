package viewtile

import (
	"fmt"
	"sort"
	"strings"
)

// CoverageReport describes how the rectangular tile set covers the complete
// equirectangular source. Missing and Overlap rectangles are disjoint cells
// merged back into readable ranges.
type CoverageReport struct {
	SourcePixels  int64       `json:"source_pixels"`
	CoveredPixels int64       `json:"covered_pixels"`
	Coverage      float64     `json:"coverage"`
	Missing       []Rectangle `json:"missing,omitempty"`
	Overlaps      []Overlap   `json:"overlaps,omitempty"`
}

type Overlap struct {
	Rectangle
	TileIDs []string `json:"tile_ids"`
}

// AnalyzeCoverage checks every source cell formed by tile boundaries. A cell is
// missing when no tile owns it and overlapping when two or more tiles own it.
func AnalyzeCoverage(m *Manifest) (*CoverageReport, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	xCuts := make([]int, 0, len(m.Tiles)*2+2)
	yCuts := make([]int, 0, len(m.Tiles)*2+2)
	xCuts = append(xCuts, 0, m.Width)
	yCuts = append(yCuts, 0, m.Height)
	for _, t := range m.Tiles {
		xCuts = append(xCuts, t.X, t.X+t.Width)
		yCuts = append(yCuts, t.Y, t.Y+t.Height)
	}
	xCuts = sortedUniqueInts(xCuts)
	yCuts = sortedUniqueInts(yCuts)

	report := &CoverageReport{SourcePixels: int64(m.Width) * int64(m.Height)}
	missing := make(map[string][]Rectangle)
	overlaps := make(map[string][]Rectangle)
	overlapIDs := make(map[string][]string)

	for yi := 0; yi+1 < len(yCuts); yi++ {
		y0, y1 := yCuts[yi], yCuts[yi+1]
		for xi := 0; xi+1 < len(xCuts); xi++ {
			x0, x1 := xCuts[xi], xCuts[xi+1]
			ids := coveringTileIDs(m, x0, x1, y0, y1)
			cell := Rectangle{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
			switch len(ids) {
			case 0:
				signature := ""
				missing[signature] = append(missing[signature], cell)
			case 1:
				report.CoveredPixels += cell.Area()
			default:
				report.CoveredPixels += cell.Area()
				sort.Strings(ids)
				signature := strings.Join(ids, "\x00")
				overlaps[signature] = append(overlaps[signature], cell)
				overlapIDs[signature] = ids
			}
		}
	}

	if report.SourcePixels > 0 {
		report.Coverage = float64(report.CoveredPixels) / float64(report.SourcePixels)
	}
	for _, cells := range missing {
		report.Missing = append(report.Missing, mergeRectangles(cells)...)
	}
	sortRectangles(report.Missing)
	for signature, cells := range overlaps {
		merged := mergeRectangles(cells)
		for _, rect := range merged {
			report.Overlaps = append(report.Overlaps, Overlap{
				Rectangle: rect,
				TileIDs:   append([]string(nil), overlapIDs[signature]...),
			})
		}
	}
	sort.Slice(report.Overlaps, func(i, j int) bool {
		a, b := report.Overlaps[i], report.Overlaps[j]
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return a.Width < b.Width
	})
	return report, nil
}

func coveringTileIDs(m *Manifest, x0, x1, y0, y1 int) []string {
	midX := float64(x0) + float64(x1-x0)/2
	midY := float64(y0) + float64(y1-y0)/2
	ids := make([]string, 0, 1)
	for _, t := range m.Tiles {
		if midX >= float64(t.X) && midX < float64(t.X+t.Width) &&
			midY >= float64(t.Y) && midY < float64(t.Y+t.Height) {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

func sortedUniqueInts(values []int) []int {
	sort.Ints(values)
	out := values[:0]
	for _, v := range values {
		if len(out) == 0 || out[len(out)-1] != v {
			out = append(out, v)
		}
	}
	return out
}

func mergeRectangles(rects []Rectangle) []Rectangle {
	rects = append([]Rectangle(nil), rects...)
	for {
		merged := false
		for i := 0; i < len(rects); i++ {
			for j := i + 1; j < len(rects); j++ {
				if combined, ok := combineRectangle(rects[i], rects[j]); ok {
					rects[i] = combined
					rects = append(rects[:j], rects[j+1:]...)
					merged = true
					break
				}
			}
			if merged {
				break
			}
		}
		if !merged {
			return rects
		}
	}
}

func combineRectangle(a, b Rectangle) (Rectangle, bool) {
	if a.X == b.X && a.Width == b.Width && a.Bottom() == b.Y {
		a.Height += b.Height
		return a, true
	}
	if b.X == a.X && b.Width == a.Width && b.Bottom() == a.Y {
		b.Height += a.Height
		return b, true
	}
	if a.Y == b.Y && a.Height == b.Height && a.Right() == b.X {
		a.Width += b.Width
		return a, true
	}
	if b.Y == a.Y && b.Height == a.Height && b.Right() == a.X {
		b.Width += a.Width
		return b, true
	}
	return Rectangle{}, false
}

func sortRectangles(rects []Rectangle) {
	sort.Slice(rects, func(i, j int) bool {
		if rects[i].Y != rects[j].Y {
			return rects[i].Y < rects[j].Y
		}
		return rects[i].X < rects[j].X
	})
}

// AuditViewport samples the viewport screen plane and reports missing or
// multiply-covered rays. Samples is the number of rays per axis.
func AuditViewport(m *Manifest, viewport Viewport, samples int) (*ViewportAudit, error) {
	return AuditViewportTiles(m, viewport, nil, samples)
}

// AuditViewportTiles is AuditViewport restricted to tileIDs. A nil tileIDs
// slice audits every tile in the manifest. Pass a request's SelectedTiles to
// verify that the selected request actually covers the full viewport.
func AuditViewportTiles(m *Manifest, viewport Viewport, tileIDs []string, samples int) (*ViewportAudit, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if err := viewport.Validate(); err != nil {
		return nil, err
	}
	if samples < 2 {
		return nil, fmt.Errorf("samples must be at least 2")
	}
	allowed := make(map[string]bool, len(tileIDs))
	for _, id := range tileIDs {
		allowed[id] = true
	}
	report := &ViewportAudit{TileHits: make(map[string]int)}
	for y := 0; y < samples; y++ {
		sy := -1 + 2*float64(y)/float64(samples-1)
		for x := 0; x < samples; x++ {
			sx := -1 + 2*float64(x)/float64(samples-1)
			dir := viewport.DirectionAt(sx, sy)
			hits := 0
			for _, t := range m.Tiles {
				if tileIDs != nil && !allowed[t.ID] {
					continue
				}
				if m.tileAngles(t).containsHalfOpen(dir) {
					hits++
					report.TileHits[t.ID]++
				}
			}
			report.Samples++
			switch {
			case hits == 0:
				report.Missing++
			case hits > 1:
				report.Overlap++
			}
		}
	}
	report.Covered = report.Samples - report.Missing
	if report.Samples > 0 {
		report.Coverage = float64(report.Covered) / float64(report.Samples)
	}
	return report, nil
}

type ViewportAudit struct {
	Samples  int            `json:"samples"`
	Covered  int            `json:"covered"`
	Missing  int            `json:"missing"`
	Overlap  int            `json:"overlap"`
	Coverage float64        `json:"coverage"`
	TileHits map[string]int `json:"tile_hits,omitempty"`
}
