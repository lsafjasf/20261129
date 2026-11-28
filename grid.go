package pcmatch

import (
	"fmt"
	"math"
)

func Voxel(p Point, cellSize float64) VoxelKey {
	return VoxelKey{
		X: int64(math.Floor(p.X / cellSize)),
		Y: int64(math.Floor(p.Y / cellSize)),
		Z: int64(math.Floor(p.Z / cellSize)),
	}
}

type SpatialGrid struct {
	cellSize float64
	cells    map[VoxelKey][]int
}

func NewSpatialGrid(points []Point, cellSize float64) *SpatialGrid {
	grid := &SpatialGrid{
		cellSize: cellSize,
		cells:    make(map[VoxelKey][]int, len(points)),
	}
	for idx, point := range points {
		key := Voxel(point, cellSize)
		grid.cells[key] = append(grid.cells[key], idx)
	}
	return grid
}

func (g *SpatialGrid) neighbors(point Point, radius float64) ([]int, error) {
	center := Voxel(point, g.cellSize)
	reach := int64(math.Ceil(radius / g.cellSize))
	if reach > 32 {
		return nil, fmt.Errorf("search radius spans %d voxels; increase voxel-size or reduce search radius", reach)
	}
	out := make([]int, 0, 32)
	for dz := -reach; dz <= reach; dz++ {
		for dy := -reach; dy <= reach; dy++ {
			for dx := -reach; dx <= reach; dx++ {
				key := VoxelKey{
					X: center.X + dx,
					Y: center.Y + dy,
					Z: center.Z + dz,
				}
				out = append(out, g.cells[key]...)
			}
		}
	}
	return out, nil
}

type candidate struct {
	prevIndex int
	currIndex int
	distance  float64
}

const maxCandidatePairs = 2_000_000

func candidatePairs(prev, curr []Point, grid *SpatialGrid, radius float64, accept func(float64) bool) ([]candidate, error) {
	radiusSquared := radius * radius
	pairs := make([]candidate, 0)
	for currIndex, current := range curr {
		neighbors, err := grid.neighbors(current, radius)
		if err != nil {
			return nil, err
		}
		for _, prevIndex := range neighbors {
			previous := prev[prevIndex]
			dx := current.X - previous.X
			dy := current.Y - previous.Y
			dz := current.Z - previous.Z
			distanceSquared := dx*dx + dy*dy + dz*dz
			distance := math.Sqrt(distanceSquared)
			if distanceSquared <= radiusSquared && accept(distance) {
				if len(pairs) >= maxCandidatePairs {
					return nil, fmt.Errorf("more than %d candidate pairs; increase voxel-size or reduce matching radius", maxCandidatePairs)
				}
				pairs = append(pairs, candidate{
					prevIndex: prevIndex,
					currIndex: currIndex,
					distance:  distance,
				})
			}
		}
	}
	sortCandidates(pairs)
	return pairs, nil
}
