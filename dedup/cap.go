package dedup

import (
	"fmt"
	"sort"
)

// capEnergy 按方向簇检查同时发声的峰值能量，超过 EnergyCap 时
// 对簇内所有声源按统一比例压缩，保证任意时刻簇能量 ≤ 上限。
func capEnergy(sources []Source, rules Rules, res *Result) []Source {
	clusters := clusterByDirection(sources, rules.AngleToleranceDeg)
	out := make([]Source, 0, len(sources))
	for _, cluster := range clusters {
		peak := peakEnergy(cluster)
		if peak <= rules.EnergyCap || peak <= 0 {
			out = append(out, cluster...)
			continue
		}
		scale := rules.EnergyCap / peak
		ids := make([]string, len(cluster))
		for i, s := range cluster {
			s.Energy *= scale
			ids[i] = s.ID
			out = append(out, s)
		}
		res.Decisions = append(res.Decisions, Decision{
			Action:  ActionCap,
			Kept:    ids,
			Dropped: ids,
			Reason: fmt.Sprintf(
				"方向簇 %v 峰值同时能量 %.3f 超过上限 %.3f，"+
					"簇内全部声源统一乘以压缩系数 %.3f，"+
					"保持相对平衡不变、仅降低整体响度。",
				ids, peak, rules.EnergyCap, scale),
		})
	}
	return out
}

// clusterByDirection 用单链接聚类把角距在容差内的声源归为一簇。
func clusterByDirection(sources []Source, tol float64) [][]Source {
	n := len(sources)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if sources[i].Dir.AngularDistance(sources[j].Dir) <= tol {
				parent[find(i)] = find(j)
			}
		}
	}
	groups := map[int][]int{}
	for i := range sources {
		r := find(i)
		groups[r] = append(groups[r], i)
	}
	roots := make([]int, 0, len(groups))
	for r := range groups {
		roots = append(roots, r)
	}
	sort.Ints(roots)
	clusters := make([][]Source, 0, len(roots))
	for _, r := range roots {
		var c []Source
		for _, idx := range groups[r] {
			c = append(c, sources[idx])
		}
		clusters = append(clusters, c)
	}
	return clusters
}

// peakEnergy 扫描时间轴，返回簇内任意时刻的最大同时能量。
func peakEnergy(cluster []Source) float64 {
	type ev struct {
		t     float64
		delta float64
	}
	var evs []ev
	for _, s := range cluster {
		evs = append(evs, ev{s.Time.Start, s.Energy}, ev{s.Time.End, -s.Energy})
	}
	// 半开区间：同一时刻先处理结束（-）再处理开始（+）。
	sort.Slice(evs, func(i, j int) bool {
		if evs[i].t != evs[j].t {
			return evs[i].t < evs[j].t
		}
		return evs[i].delta < evs[j].delta
	})
	var cur, peak float64
	for _, e := range evs {
		cur += e.delta
		if cur > peak {
			peak = cur
		}
	}
	return peak
}
