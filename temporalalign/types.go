package temporalalign

import (
	"math"
	"sort"
	"time"
)

// ColorFrame is a timestamped RGB frame.
type ColorFrame struct {
	ID     int
	Time   time.Duration
	Width  int
	Height int
	K      [9]float64
	// Pose maps camera coordinates into world coordinates.
	Pose [16]float64
	// ColorRGB is row-major RGB data. It is retained but never mutated.
	ColorRGB []uint8
}

// DepthFrame is a timestamped metric depth frame.
type DepthFrame struct {
	ID     int
	Time   time.Duration
	Width  int
	Height int
	K      [9]float64
	Pose   [16]float64
	// Depth is row-major metric depth along the camera Z axis.
	Depth []float32
}

// View is the free viewpoint to which source frames should be reprojected.
type View struct {
	Width  int
	Height int
	K      [9]float64
	Pose   [16]float64
}

// Candidate is one depth frame temporally bracketing the target timestamp.
type Candidate struct {
	FrameID       int
	Time          time.Duration
	Delta         time.Duration
	Before        bool
	DepthError    float64
	DepthConflict float64
	// Occlusion is the fraction of supported target pixels missing in this candidate.
	Occlusion     float64
	ValidPixels   int
	SampleCount   int
	Coverage      float64
	WeightedScore float64
	Selected      bool
}

// TileEvidence stores local evidence for one image tile.
type TileEvidence struct {
	TileX       int
	TileY       int
	Candidates  []Candidate
	SelectedID  int
	BeforeID    int
	AfterID     int
	ValidPixels int
}

// FramePairCount records how many tiles selected a before/after pair.
type FramePairCount struct {
	BeforeID  int
	AfterID   int
	TileCount int
}

// Evidence is the complete alignment result.
type Evidence struct {
	TargetTime     time.Duration
	TileWidth      int
	TileHeight     int
	DepthTolerance float64
	Tiles          [][]TileEvidence
	FramePairs     []FramePairCount
}

// AlignerConfig controls candidate search and local evidence scoring.
type AlignerConfig struct {
	MaxTimeDelta    time.Duration
	TileWidth       int
	TileHeight      int
	DepthTolerance  float64
	OcclusionWeight float64
	// TimeWeight is applied to delta / MaxTimeDelta, so the score stays dimensionless.
	TimeWeight float64
}

func (c AlignerConfig) normalized() AlignerConfig {
	if c.MaxTimeDelta <= 0 {
		c.MaxTimeDelta = 100 * time.Millisecond
	}
	if c.TileWidth <= 0 {
		c.TileWidth = 32
	}
	if c.TileHeight <= 0 {
		c.TileHeight = 32
	}
	if c.DepthTolerance <= 0 || math.IsNaN(c.DepthTolerance) {
		c.DepthTolerance = 0.05
	}
	if c.OcclusionWeight <= 0 || math.IsNaN(c.OcclusionWeight) {
		c.OcclusionWeight = 2
	}
	if c.TimeWeight <= 0 || math.IsNaN(c.TimeWeight) {
		c.TimeWeight = 0.1
	}
	return c
}

func (f DepthFrame) dimensionsOK() bool {
	return f.Width > 0 && f.Height > 0 && len(f.Depth) == f.Width*f.Height
}

func sortDepthFrames(frames []DepthFrame) []DepthFrame {
	out := append([]DepthFrame(nil), frames...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time == out[j].Time {
			return out[i].ID < out[j].ID
		}
		return out[i].Time < out[j].Time
	})
	return out
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
