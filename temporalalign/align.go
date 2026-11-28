package temporalalign

import (
	"errors"
	"math"
	"sort"
	"time"
)

// Aligner finds per-tile before/after depth candidates for a color timestamp.
type Aligner struct {
	config AlignerConfig
}

func NewAligner(config AlignerConfig) *Aligner {
	return &Aligner{config: config.normalized()}
}

func (a *Aligner) Align(color ColorFrame, depthFrames []DepthFrame, target View) (*Evidence, error) {
	if color.Width <= 0 || color.Height <= 0 {
		return nil, errors.New("color frame has invalid dimensions")
	}
	if target.Width <= 0 || target.Height <= 0 {
		return nil, errors.New("target view has invalid dimensions")
	}
	if target.K[0] <= 0 || target.K[4] <= 0 {
		return nil, errors.New("target view has invalid camera intrinsics")
	}
	if !validRigidPose(target.Pose) {
		return nil, errors.New("target view has invalid rigid pose")
	}
	if len(depthFrames) == 0 {
		return nil, errors.New("no depth frame provided")
	}
	for _, frame := range depthFrames {
		if !frame.dimensionsOK() {
			return nil, errors.New("depth frame has invalid dimensions or depth buffer")
		}
		if frame.K[0] <= 0 || frame.K[4] <= 0 {
			return nil, errors.New("depth frame has invalid camera intrinsics")
		}
		if !validRigidPose(frame.Pose) {
			return nil, errors.New("depth frame has invalid rigid pose")
		}
	}

	ordered := sortDepthFrames(depthFrames)
	candidates := temporalCandidates(color.Time, ordered, a.config.MaxTimeDelta)
	if len(candidates) == 0 {
		return nil, errors.New("no depth frame within configured time window")
	}

	buffers := make([]*renderBuffer, len(candidates))
	for i, frame := range candidates {
		buffer := newRenderBuffer(target.Width, target.Height)
		buffer.splat(frame, target)
		buffers[i] = buffer
	}

	columns := ceilDiv(target.Width, a.config.TileWidth)
	rows := ceilDiv(target.Height, a.config.TileHeight)
	tiles := make([][]TileEvidence, rows)
	framePairCounts := make(map[[2]int]int)

	for tileY := 0; tileY < rows; tileY++ {
		tiles[tileY] = make([]TileEvidence, columns)
		for tileX := 0; tileX < columns; tileX++ {
			tile := a.evaluateTile(color.Time, tileX, tileY, target, candidates, buffers)
			tiles[tileY][tileX] = tile
			if tile.BeforeID >= 0 && tile.AfterID >= 0 {
				framePairCounts[[2]int{tile.BeforeID, tile.AfterID}]++
			}
		}
	}

	return &Evidence{
		TargetTime:     color.Time,
		TileWidth:      a.config.TileWidth,
		TileHeight:     a.config.TileHeight,
		DepthTolerance: a.config.DepthTolerance,
		Tiles:          tiles,
		FramePairs:     framePairRanking(framePairCounts),
	}, nil
}

func framePairRanking(counts map[[2]int]int) []FramePairCount {
	pairs := make([]FramePairCount, 0, len(counts))
	for pair, count := range counts {
		pairs = append(pairs, FramePairCount{BeforeID: pair[0], AfterID: pair[1], TileCount: count})
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].TileCount != pairs[j].TileCount {
			return pairs[i].TileCount > pairs[j].TileCount
		}
		if pairs[i].BeforeID != pairs[j].BeforeID {
			return pairs[i].BeforeID < pairs[j].BeforeID
		}
		return pairs[i].AfterID < pairs[j].AfterID
	})
	return pairs
}

func temporalCandidates(targetTime time.Duration, frames []DepthFrame, window time.Duration) []DepthFrame {
	out := make([]DepthFrame, 0, len(frames))
	for i := range frames {
		frame := frames[i]
		if absDuration(frame.Time-targetTime) > window {
			continue
		}
		out = append(out, frame)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time == out[j].Time {
			return out[i].ID < out[j].ID
		}
		return out[i].Time < out[j].Time
	})
	if len(out) > 6 {
		out = nearestCandidates(targetTime, out)
	}
	return out
}

func nearestCandidates(targetTime time.Duration, frames []DepthFrame) []DepthFrame {
	before := make([]DepthFrame, 0, 3)
	after := make([]DepthFrame, 0, 3)
	for _, frame := range frames {
		if frame.Time < targetTime {
			before = append(before, frame)
			if len(before) > 3 {
				before = before[len(before)-3:]
			}
		} else {
			after = append(after, frame)
			if len(after) > 3 {
				after = after[:3]
			}
		}
	}
	return append(before, after...)
}

func (a *Aligner) evaluateTile(targetTime time.Duration, tileX, tileY int, target View, frames []DepthFrame, buffers []*renderBuffer) TileEvidence {
	x0 := tileX * a.config.TileWidth
	y0 := tileY * a.config.TileHeight
	x1 := clampInt(x0+a.config.TileWidth, 0, target.Width)
	y1 := clampInt(y0+a.config.TileHeight, 0, target.Height)
	pixelCount := (x1 - x0) * (y1 - y0)

	references := make([]float64, pixelCount)
	supported := make([]bool, pixelCount)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			index := y*target.Width + x
			localIndex := (y-y0)*(x1-x0) + (x - x0)
			values := make([]float64, 0, len(buffers))
			for _, buffer := range buffers {
				if sample := buffer.depths[index]; sample.available {
					values = append(values, float64(sample.depth))
				}
			}
			if len(values) > 0 {
				if len(values) == 2 {
					references[localIndex] = math.Min(values[0], values[1])
				} else if len(values) == 1 {
					references[localIndex] = values[0]
				} else {
					references[localIndex] = median(values)
				}
				supported[localIndex] = true
			}
		}
	}

	tile := TileEvidence{TileX: tileX, TileY: tileY, SelectedID: -1, BeforeID: -1, AfterID: -1}
	for i, frame := range frames {
		candidate := a.evaluateCandidate(targetTime, frame, buffers[i], x0, y0, x1, y1, target.Width, references, supported, pixelCount)
		tile.Candidates = append(tile.Candidates, candidate)
	}
	sort.SliceStable(tile.Candidates, func(i, j int) bool {
		if tile.Candidates[i].Before != tile.Candidates[j].Before {
			return tile.Candidates[i].Before
		}
		if tile.Candidates[i].Time != tile.Candidates[j].Time {
			return tile.Candidates[i].Time < tile.Candidates[j].Time
		}
		return tile.Candidates[i].FrameID < tile.Candidates[j].FrameID
	})
	selectTileCandidates(&tile)
	return tile
}

func (a *Aligner) evaluateCandidate(targetTime time.Duration, frame DepthFrame, buffer *renderBuffer, x0, y0, x1, y1, stride int, references []float64, supported []bool, pixelCount int) Candidate {
	residuals := make([]float64, 0, len(references))
	conflicts := 0
	occluded := 0
	valid := 0

	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			index := y*stride + x
			sample := buffer.depths[index]
			localIndex := (y-y0)*(x1-x0) + (x - x0)
			if !sample.available {
				if supported[localIndex] {
					occluded++
				}
				continue
			}
			valid++
			if supported[localIndex] {
				reference := references[localIndex]
				residual := math.Abs(float64(sample.depth)-reference) / math.Max(reference, 1e-6)
				residuals = append(residuals, residual)
				if residual > a.config.DepthTolerance {
					conflicts++
				}
			}
		}
	}

	depthError := median(residuals)
	depthConflict := float64(conflicts) / float64(max(1, len(residuals)))
	supportedCount := 0
	for _, ok := range supported {
		if ok {
			supportedCount++
		}
	}
	occlusionRatio := float64(occluded) / float64(max(1, supportedCount))
	delta := absDuration(frame.Time - targetTime)
	coverage := float64(valid) / float64(pixelCount)
	normalizedTime := float64(delta) / float64(a.config.MaxTimeDelta)
	score := depthError + depthConflict + a.config.OcclusionWeight*occlusionRatio + a.config.TimeWeight*normalizedTime

	return Candidate{
		FrameID:       frame.ID,
		Time:          frame.Time,
		Delta:         delta,
		Before:        frame.Time < targetTime,
		DepthError:    depthError,
		DepthConflict: depthConflict,
		Occlusion:     occlusionRatio,
		ValidPixels:   valid,
		SampleCount:   len(residuals),
		Coverage:      coverage,
		WeightedScore: score,
	}
}

func selectTileCandidates(tile *TileEvidence) {
	bestOverall := math.Inf(1)
	bestBefore := math.Inf(1)
	bestAfter := math.Inf(1)
	var bestDelta, bestBeforeDelta, bestAfterDelta time.Duration
	for i := range tile.Candidates {
		candidate := &tile.Candidates[i]
		candidate.Selected = false
		if candidate.SampleCount == 0 {
			continue
		}
		if candidate.WeightedScore < bestOverall ||
			(candidate.WeightedScore == bestOverall && (tile.SelectedID < 0 || candidate.Delta < bestDelta ||
				(candidate.Delta == bestDelta && candidate.FrameID < tile.SelectedID))) {
			bestOverall = candidate.WeightedScore
			bestDelta = candidate.Delta
			if tile.SelectedID >= 0 {
				for previous := range tile.Candidates {
					if tile.Candidates[previous].FrameID == tile.SelectedID {
						tile.Candidates[previous].Selected = false
					}
				}
			}
			tile.SelectedID = candidate.FrameID
			candidate.Selected = true
		}
		if candidate.Before && (candidate.WeightedScore < bestBefore ||
			(candidate.WeightedScore == bestBefore && (tile.BeforeID < 0 || candidate.Delta < bestBeforeDelta ||
				(candidate.Delta == bestBeforeDelta && candidate.FrameID < tile.BeforeID)))) {
			bestBefore = candidate.WeightedScore
			bestBeforeDelta = candidate.Delta
			tile.BeforeID = candidate.FrameID
		}
		if !candidate.Before && (candidate.WeightedScore < bestAfter ||
			(candidate.WeightedScore == bestAfter && (tile.AfterID < 0 || candidate.Delta < bestAfterDelta ||
				(candidate.Delta == bestAfterDelta && candidate.FrameID < tile.AfterID)))) {
			bestAfter = candidate.WeightedScore
			bestAfterDelta = candidate.Delta
			tile.AfterID = candidate.FrameID
		}
	}
	if tile.BeforeID < 0 && tile.SelectedID >= 0 {
		tile.BeforeID = tile.SelectedID
	}
	if tile.AfterID < 0 && tile.SelectedID >= 0 {
		tile.AfterID = tile.SelectedID
	}
	tile.ValidPixels = tilePixelValidCount(tile.Candidates)
}

func tilePixelValidCount(candidates []Candidate) int {
	valid := 0
	for _, candidate := range candidates {
		valid = max(valid, candidate.ValidPixels)
	}
	return valid
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func ceilDiv(value, divisor int) int {
	return (value + divisor - 1) / divisor
}
