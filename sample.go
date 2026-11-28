package pcmatch

import (
	"hash/fnv"
	"math"
	"sort"
)

func sampleHash(seed int64, point Point) uint64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte("pcmatch-sample-v1"))
	var seedBytes [8]byte
	for i := range seedBytes {
		seedBytes[i] = byte(seed >> (uint(i) * 8))
	}
	_, _ = hasher.Write(seedBytes[:])
	var valueBytes [8]byte
	for _, value := range []float64{point.X, point.Y, point.Z} {
		bits := math.Float64bits(value)
		for i := range valueBytes {
			valueBytes[i] = byte(bits >> (uint(i) * 8))
		}
		_, _ = hasher.Write(valueBytes[:])
	}
	return hasher.Sum64()
}

func keyHash(seed int64, key VoxelKey) uint64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte("pcmatch-voxel-v1"))
	var seedBytes [8]byte
	for i := range seedBytes {
		seedBytes[i] = byte(seed >> (uint(i) * 8))
	}
	_, _ = hasher.Write(seedBytes[:])
	var intBytes [8]byte
	for _, value := range []int64{key.X, key.Y, key.Z} {
		bits := uint64(value)
		for i := range intBytes {
			intBytes[i] = byte(bits >> (uint(i) * 8))
		}
		_, _ = hasher.Write(intBytes[:])
	}
	return hasher.Sum64()
}

func SamplePoints(points []Point, cellSize float64, limit int, seed int64) []Point {
	if limit <= 0 || limit >= len(points) {
		return append([]Point(nil), points...)
	}
	groups := make(map[VoxelKey][]int)
	for idx, point := range points {
		key := Voxel(point, cellSize)
		groups[key] = append(groups[key], idx)
	}
	keys := make([]VoxelKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].X != keys[j].X {
			return keys[i].X < keys[j].X
		}
		if keys[i].Y != keys[j].Y {
			return keys[i].Y < keys[j].Y
		}
		return keys[i].Z < keys[j].Z
	})
	if len(keys) > limit {
		sort.Slice(keys, func(i, j int) bool {
			left := keyHash(seed, keys[i])
			right := keyHash(seed, keys[j])
			if left != right {
				return left < right
			}
			if keys[i].X != keys[j].X {
				return keys[i].X < keys[j].X
			}
			if keys[i].Y != keys[j].Y {
				return keys[i].Y < keys[j].Y
			}
			return keys[i].Z < keys[j].Z
		})
		keys = keys[:limit]
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].X != keys[j].X {
				return keys[i].X < keys[j].X
			}
			if keys[i].Y != keys[j].Y {
				return keys[i].Y < keys[j].Y
			}
			return keys[i].Z < keys[j].Z
		})
	}
	sampled := make([]Point, 0, len(keys))
	for _, key := range keys {
		best := groups[key][0]
		bestHash := sampleHash(seed, points[best])
		for _, idx := range groups[key][1:] {
			hash := sampleHash(seed, points[idx])
			if hash < bestHash || (hash == bestHash && idx < best) {
				best = idx
				bestHash = hash
			}
		}
		sampled = append(sampled, points[best])
	}
	return sampled
}
