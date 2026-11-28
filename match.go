package pcmatch

import (
	"errors"
	"math"
	"sort"
)

const (
	StatusStable     = "stable"
	StatusTeleport   = "teleport"
	EventAppeared    = "appeared"
	EventDisappeared = "disappeared"
	EventTeleport    = "teleport"
)

func DefaultParameters() Parameters {
	return Parameters{
		VoxelSize:         0.05,
		MatchRadius:       0.08,
		TeleportThreshold: 0.25,
		TeleportRadius:    0.50,
		SampleSize:        5000,
		SampleSeed:        20261129,
		HeatmapCell:       0.10,
	}
}

func validateParameters(params Parameters) error {
	if params.VoxelSize <= 0 || params.MatchRadius <= 0 || params.TeleportRadius <= 0 || params.HeatmapCell <= 0 {
		return errors.New("voxel size, radii, and heatmap cell must be positive")
	}
	if params.MatchRadius > params.TeleportRadius {
		return errors.New("teleport radius must be at least match radius")
	}
	if params.TeleportThreshold <= 0 {
		return errors.New("teleport threshold must be positive")
	}
	if params.TeleportThreshold < params.MatchRadius {
		return errors.New("teleport threshold must be at least match radius")
	}
	if params.TeleportThreshold > params.TeleportRadius {
		return errors.New("teleport threshold must not exceed teleport radius")
	}
	if int64(params.TeleportRadius/params.VoxelSize) > 32 {
		return errors.New("teleport radius spans more than 32 voxels; increase voxel-size or reduce teleport-radius")
	}
	return nil
}

func MatchFrames(prevInput, currInput []Point, params Parameters) (*Result, error) {
	if err := validateParameters(params); err != nil {
		return nil, err
	}
	prev := SamplePoints(prevInput, params.VoxelSize, params.SampleSize, params.SampleSeed)
	curr := SamplePoints(currInput, params.VoxelSize, params.SampleSize, params.SampleSeed+1)
	grid := NewSpatialGrid(prev, params.VoxelSize)

	usedPrev := make(map[int]bool)
	usedCurr := make(map[int]bool)
	matches := make([]Match, 0)
	stableCandidates, err := candidatePairs(
		prev, curr, grid, params.MatchRadius,
		func(distance float64) bool { return distance < params.TeleportThreshold },
	)
	if err != nil {
		return nil, err
	}
	for _, pair := range stableCandidates {
		if usedPrev[pair.prevIndex] || usedCurr[pair.currIndex] {
			continue
		}
		usedPrev[pair.prevIndex] = true
		usedCurr[pair.currIndex] = true
		matches = append(matches, newMatch(prev, curr, pair, StatusStable))
	}
	teleportCandidates, err := candidatePairs(
		prev, curr, grid, params.TeleportRadius,
		func(distance float64) bool { return distance >= params.TeleportThreshold },
	)
	if err != nil {
		return nil, err
	}
	for _, pair := range teleportCandidates {
		if usedPrev[pair.prevIndex] || usedCurr[pair.currIndex] {
			continue
		}
		usedPrev[pair.prevIndex] = true
		usedCurr[pair.currIndex] = true
		matches = append(matches, newMatch(prev, curr, pair, StatusTeleport))
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Status != matches[j].Status {
			return matches[i].Status < matches[j].Status
		}
		if matches[i].PrevIndex != matches[j].PrevIndex {
			return matches[i].PrevIndex < matches[j].PrevIndex
		}
		return matches[i].CurrIndex < matches[j].CurrIndex
	})

	events := make([]Event, 0)
	for currIndex, point := range curr {
		if usedCurr[currIndex] {
			continue
		}
		events = append(events, Event{
			Kind:     EventAppeared,
			Index:    point.Index,
			X:        point.X,
			Y:        point.Y,
			Z:        point.Z,
			PairHint: -1,
		})
	}
	for prevIndex, point := range prev {
		if usedPrev[prevIndex] {
			continue
		}
		events = append(events, Event{
			Kind:     EventDisappeared,
			Index:    point.Index,
			X:        point.X,
			Y:        point.Y,
			Z:        point.Z,
			PairHint: -1,
		})
	}
	for _, match := range matches {
		if match.Status == StatusTeleport {
			events = append(events, Event{
				Kind:     EventTeleport,
				Index:    match.CurrIndex,
				X:        match.CurrX,
				Y:        match.CurrY,
				Z:        match.CurrZ,
				PairHint: match.PrevIndex,
				Distance: match.Distance,
			})
		}
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].Kind != events[j].Kind {
			return events[i].Kind < events[j].Kind
		}
		if events[i].Index != events[j].Index {
			return events[i].Index < events[j].Index
		}
		return events[i].PairHint < events[j].PairHint
	})

	matches = attachReprojection(prev, curr, matches, params.VoxelSize)
	errorGrid := BuildErrorGrid(matches, params.HeatmapCell)
	statistics := BuildStatistics(matches)
	for _, event := range events {
		switch event.Kind {
		case EventAppeared:
			statistics.Appeared++
		case EventDisappeared:
			statistics.Disappeared++
		}
	}
	return &Result{
		Matches:        matches,
		Events:         events,
		Parameters:     params,
		PrevInputCount: len(prevInput),
		CurrInputCount: len(currInput),
		PrevSampleSize: len(prev),
		CurrSampleSize: len(curr),
		ErrorGrid:      errorGrid,
		Statistics:     statistics,
	}, nil
}

func newMatch(prev, curr []Point, pair candidate, status string) Match {
	previous := prev[pair.prevIndex]
	current := curr[pair.currIndex]
	return Match{
		PrevIndex: previous.Index,
		CurrIndex: current.Index,
		PrevX:     previous.X,
		PrevY:     previous.Y,
		PrevZ:     previous.Z,
		CurrX:     current.X,
		CurrY:     current.Y,
		CurrZ:     current.Z,
		Distance:  pair.distance,
		DeltaX:    current.X - previous.X,
		DeltaY:    current.Y - previous.Y,
		DeltaZ:    current.Z - previous.Z,
		Status:    status,
	}
}

func sortCandidates(pairs []candidate) {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].distance != pairs[j].distance {
			return pairs[i].distance < pairs[j].distance
		}
		if pairs[i].prevIndex != pairs[j].prevIndex {
			return pairs[i].prevIndex < pairs[j].prevIndex
		}
		return pairs[i].currIndex < pairs[j].currIndex
	})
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

func percentile(values []float64, percentileValue float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	position := percentileValue * float64(len(sorted)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return sorted[lower]
	}
	fraction := position - float64(lower)
	return sorted[lower]*(1-fraction) + sorted[upper]*fraction
}
