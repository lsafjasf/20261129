package viewtile

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
)

const (
	ProjectionEquirectangular = "equirectangular"
	Version                   = 1
)

// Manifest describes an equirectangular 360 source and the rectangular tile
// ranges cut from it. Rectangles use source pixels and are half-open:
// [X, X+Width) x [Y, Y+Height).
type Manifest struct {
	Version    int     `json:"version"`
	Projection string  `json:"projection"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Duration   float64 `json:"duration,omitempty"`
	Tiles      []Tile  `json:"tiles"`
}

// Tile is one rectangular range in the equirectangular source.
type Tile struct {
	ID       string    `json:"id"`
	X        int       `json:"x"`
	Y        int       `json:"y"`
	Width    int       `json:"width"`
	Height   int       `json:"height"`
	Segments []Segment `json:"segments,omitempty"`
}

// Segment is a temporal media segment for a tile, in seconds.
type Segment struct {
	Start    float64 `json:"start"`
	Duration float64 `json:"duration"`
	URI      string  `json:"uri"`
}

// Rectangle is an axis-aligned rectangle in source pixels.
type Rectangle struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (r Rectangle) Empty() bool {
	return r.Width <= 0 || r.Height <= 0
}

func (r Rectangle) Right() int  { return r.X + r.Width }
func (r Rectangle) Bottom() int { return r.Y + r.Height }
func (r Rectangle) Area() int64 { return int64(r.Width) * int64(r.Height) }

// LoadManifest reads and validates a JSON manifest.
func LoadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks manifest structure. Coverage holes and overlaps are reported
// separately by AnalyzeCoverage because they are useful even in partly
// populated manifests.
func (m *Manifest) Validate() error {
	if m.Version != 0 && m.Version != Version {
		return fmt.Errorf("unsupported manifest version %d", m.Version)
	}
	if m.Projection != "" && m.Projection != ProjectionEquirectangular {
		return fmt.Errorf("unsupported projection %q", m.Projection)
	}
	if m.Width <= 0 || m.Height <= 0 {
		return errors.New("manifest width and height must be positive")
	}
	if m.Duration < 0 || math.IsNaN(m.Duration) || math.IsInf(m.Duration, 0) {
		return errors.New("manifest duration must be finite and non-negative")
	}
	if len(m.Tiles) == 0 {
		return errors.New("manifest has no tiles")
	}

	ids := make(map[string]struct{}, len(m.Tiles))
	for i, t := range m.Tiles {
		if t.ID == "" {
			return fmt.Errorf("tile %d: id is required", i)
		}
		if _, ok := ids[t.ID]; ok {
			return fmt.Errorf("tile %q: duplicate id", t.ID)
		}
		ids[t.ID] = struct{}{}
		if t.X < 0 || t.Y < 0 || t.Width <= 0 || t.Height <= 0 {
			return fmt.Errorf("tile %q: invalid rectangle", t.ID)
		}
		if t.X+t.Width > m.Width || t.Y+t.Height > m.Height {
			return fmt.Errorf("tile %q: rectangle exceeds source dimensions", t.ID)
		}
		if err := validateSegments(t); err != nil {
			return err
		}
	}
	return nil
}

func validateSegments(t Tile) error {
	if len(t.Segments) == 0 {
		return nil
	}
	segments := append([]Segment(nil), t.Segments...)
	sort.SliceStable(segments, func(i, j int) bool {
		return segments[i].Start < segments[j].Start
	})
	var previousEnd float64
	for i, s := range segments {
		if s.URI == "" {
			return fmt.Errorf("tile %q segment %d: uri is required", t.ID, i)
		}
		if s.Start < 0 || s.Duration <= 0 ||
			math.IsNaN(s.Start) || math.IsNaN(s.Duration) ||
			math.IsInf(s.Start, 0) || math.IsInf(s.Duration, 0) {
			return fmt.Errorf("tile %q segment %d: invalid time range", t.ID, i)
		}
		if i > 0 && s.Start < previousEnd-1e-9 {
			return fmt.Errorf("tile %q segment %d: overlaps previous segment", t.ID, i)
		}
		previousEnd = s.Start + s.Duration
	}
	return nil
}

func (t Tile) Rect() Rectangle {
	return Rectangle{X: t.X, Y: t.Y, Width: t.Width, Height: t.Height}
}

func (t Tile) SegmentAt(at float64) (Segment, bool) {
	for _, s := range t.Segments {
		if at >= s.Start-1e-9 && at < s.Start+s.Duration-1e-9 {
			return s, true
		}
	}
	return Segment{}, false
}
