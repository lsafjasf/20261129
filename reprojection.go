package pcmatch

import (
	"math"
	"sort"
)

type localMotion struct {
	count int
	x     float64
	y     float64
	z     float64
}

func attachReprojection(prev, curr []Point, matches []Match, cellSize float64) []Match {
	motionGrid := make(map[VoxelKey]localMotion)
	for _, match := range matches {
		if match.Status != StatusStable {
			continue
		}
		point := Point{X: match.PrevX, Y: match.PrevY, Z: match.PrevZ, Index: match.PrevIndex}
		key := Voxel(point, cellSize)
		motion := motionGrid[key]
		motion.count++
		motion.x += match.DeltaX
		motion.y += match.DeltaY
		motion.z += match.DeltaZ
		motionGrid[key] = motion
	}
	for key, motion := range motionGrid {
		motion.x /= float64(motion.count)
		motion.y /= float64(motion.count)
		motion.z /= float64(motion.count)
		motionGrid[key] = motion
	}

	for idx, match := range matches {
		point := Point{X: match.PrevX, Y: match.PrevY, Z: match.PrevZ, Index: match.PrevIndex}
		motion := nearestLocalMotion(point, motionGrid, cellSize)
		predictedX := point.X + motion.x
		predictedY := point.Y + motion.y
		predictedZ := point.Z + motion.z
		residualX := match.CurrX - predictedX
		residualY := match.CurrY - predictedY
		residualZ := match.CurrZ - predictedZ
		matches[idx].ReprojectionDeltaX = residualX
		matches[idx].ReprojectionDeltaY = residualY
		matches[idx].ReprojectionDeltaZ = residualZ
		matches[idx].ReprojectionError = math.Sqrt(
			residualX*residualX + residualY*residualY + residualZ*residualZ,
		)
	}
	return matches
}

func nearestLocalMotion(point Point, motionGrid map[VoxelKey]localMotion, cellSize float64) localMotion {
	key := Voxel(point, cellSize)
	if motion, ok := motionGrid[key]; ok {
		return motion
	}
	if len(motionGrid) == 0 {
		return localMotion{}
	}
	maxRadius := int64(1)
	for maxRadius <= 64 {
		bestKey := VoxelKey{}
		bestDistance := math.Inf(1)
		found := false
		for dz := -maxRadius; dz <= maxRadius; dz++ {
			if absInt64(dz) != maxRadius {
				continue
			}
			for dy := -maxRadius; dy <= maxRadius; dy++ {
				for dx := -maxRadius; dx <= maxRadius; dx++ {
					if absInt64(dz) != maxRadius && absInt64(dy) != maxRadius && absInt64(dx) != maxRadius {
						continue
					}
					candidateKey := VoxelKey{X: key.X + dx, Y: key.Y + dy, Z: key.Z + dz}
					if _, ok := motionGrid[candidateKey]; !ok {
						continue
					}
					dxWorld := float64(dx) * cellSize
					dyWorld := float64(dy) * cellSize
					dzWorld := float64(dz) * cellSize
					distance := dxWorld*dxWorld + dyWorld*dyWorld + dzWorld*dzWorld
					if distance < bestDistance || (distance == bestDistance && voxelLess(candidateKey, bestKey)) {
						bestDistance = distance
						bestKey = candidateKey
						found = true
					}
				}
			}
		}
		if found {
			return motionGrid[bestKey]
		}
		maxRadius++
	}
	bestKey := VoxelKey{}
	bestDistance := math.Inf(1)
	for candidateKey := range motionGrid {
		dx := float64(candidateKey.X-key.X) * cellSize
		dy := float64(candidateKey.Y-key.Y) * cellSize
		dz := float64(candidateKey.Z-key.Z) * cellSize
		distance := dx*dx + dy*dy + dz*dz
		if distance < bestDistance || (distance == bestDistance && voxelLess(candidateKey, bestKey)) {
			bestDistance = distance
			bestKey = candidateKey
		}
	}
	return motionGrid[bestKey]
}

func voxelLess(left, right VoxelKey) bool {
	if left.X != right.X {
		return left.X < right.X
	}
	if left.Y != right.Y {
		return left.Y < right.Y
	}
	return left.Z < right.Z
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func BuildErrorGrid(matches []Match, cellSize float64) []ErrorCell {
	type accumulator struct {
		key   VoxelKey
		minX  float64
		minY  float64
		sum   float64
		max   float64
		count int
	}
	cells := make(map[VoxelKey]*accumulator)
	for _, match := range matches {
		key := VoxelKey{
			X: int64(math.Floor(match.CurrX / cellSize)),
			Y: int64(math.Floor(match.CurrY / cellSize)),
		}
		cell := cells[key]
		if cell == nil {
			cell = &accumulator{
				key:  key,
				minX: float64(key.X) * cellSize,
				minY: float64(key.Y) * cellSize,
				max:  -math.MaxFloat64,
			}
			cells[key] = cell
		}
		cell.count++
		cell.sum += match.ReprojectionError
		if match.ReprojectionError > cell.max {
			cell.max = match.ReprojectionError
		}
	}
	out := make([]ErrorCell, 0, len(cells))
	for _, cell := range cells {
		out = append(out, ErrorCell{
			X:     cell.key.X,
			Y:     cell.key.Y,
			MinX:  cell.minX,
			MinY:  cell.minY,
			Count: cell.count,
			Mean:  cell.sum / float64(cell.count),
			Max:   cell.max,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Y != out[j].Y {
			return out[i].Y < out[j].Y
		}
		return out[i].X < out[j].X
	})
	return out
}

func BuildStatistics(matches []Match) Statistics {
	distances := make([]float64, 0, len(matches))
	reprojections := make([]float64, 0, len(matches))
	var sumDistance float64
	var sumReprojection float64
	var teleportCount int
	for _, match := range matches {
		distances = append(distances, match.Distance)
		reprojections = append(reprojections, match.ReprojectionError)
		sumDistance += match.Distance
		sumReprojection += match.ReprojectionError
		if match.Status == StatusTeleport {
			teleportCount++
		}
	}
	stats := Statistics{
		StableMatches:   len(matches) - teleportCount,
		TeleportMatches: teleportCount,
	}
	if len(matches) > 0 {
		stats.MeanDistance = sumDistance / float64(len(matches))
		stats.MedianDistance = median(distances)
		stats.P95Distance = percentile(distances, 0.95)
		stats.MaxDistance = maxFloat(distances)
		stats.MeanReprojection = sumReprojection / float64(len(matches))
		stats.MedianReprojection = median(reprojections)
		stats.P95Reprojection = percentile(reprojections, 0.95)
		stats.MaxReprojection = maxFloat(reprojections)
	}
	return stats
}

func maxFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	result := values[0]
	for _, value := range values[1:] {
		if value > result {
			result = value
		}
	}
	return result
}
