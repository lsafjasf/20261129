package panoseam

import (
	"image"
	"math"
	"sort"
)

// DiffStats 描述一组逐行颜色差异（欧氏距离，0..255 量级）的分布。
type DiffStats struct {
	N      int
	Mean   float64
	Median float64
	P95    float64
	Max    float64
}

func summarize(d []float64) DiffStats {
	if len(d) == 0 {
		return DiffStats{}
	}
	sorted := append([]float64(nil), d...)
	sort.Float64s(sorted)
	var sum float64
	for _, v := range sorted {
		sum += v
	}
	return DiffStats{
		N:      len(sorted),
		Mean:   sum / float64(len(sorted)),
		Median: sorted[len(sorted)*50/100],
		P95:    sorted[len(sorted)*95/100],
		Max:    sorted[len(sorted)-1],
	}
}

// columnEuclid 逐行返回两列像素的 RGB 欧氏距离；rowStride>1 时抽样行。
func columnEuclid(img image.Image, g Grid, colA, colB, rowStride int) []float64 {
	if rowStride < 1 {
		rowStride = 1
	}
	out := make([]float64, 0, g.H/rowStride+1)
	for y := 0; y < g.H; y += rowStride {
		_, e := ColorDist(rgbAt(img, colA, y), rgbAt(img, colB, y))
		out = append(out, e)
	}
	return out
}

// SeamReport 是拼接缝与内部连续性的对比结果。
type SeamReport struct {
	Bands           int         // 纬度带数量
	SeamByBand      []DiffStats // 每带内边界列对（K 对取并集）的差异
	SeamOverall     DiffStats
	Interior        DiffStats // 图像内部相邻列对的差异基线
	SeamToBaseP95   float64   // 接缝 P95 / 内部 P95
	SeamNearest     DiffStats // 仅最近一对跨缝列（列距 1）
	InteriorNearest DiffStats // 同列距的内部基线
	SeamToBaseMed   float64   // 接缝中位数 / 内部中位数（主判定指标，抗阶跃）
}

// AssessSeam 比较左右边界各 cols 对列，并与内部相邻列基线对比。
// 行按纬度等分为 bands 个带，rowStride 控制行抽样密度。
func AssessSeam(img image.Image, g Grid, cols, bands, rowStride int) SeamReport {
	if cols < 1 {
		cols = 1
	}
	if bands < 1 {
		bands = 1
	}
	rep := SeamReport{Bands: bands, SeamByBand: make([]DiffStats, bands)}
	bandDiffs := make([][]float64, bands)
	var all []float64
	var nearest []float64

	for k := 0; k < cols; k++ {
		// 第 k 对列在球面上相距 2k+1 个列距（跨越 lon=0 回绕），
		// 与内部基线的列距严格对应，避免高频纹理被误判为接缝。
		left := k
		right := g.W - 1 - k
		d := columnEuclid(img, g, left, right, rowStride)
		for i, v := range d {
			y := i * rowStride
			b := y * bands / g.H
			if b >= bands {
				b = bands - 1
			}
			bandDiffs[b] = append(bandDiffs[b], v)
			all = append(all, v)
			if k == 0 {
				nearest = append(nearest, v)
			}
		}
	}
	for b := 0; b < bands; b++ {
		rep.SeamByBand[b] = summarize(bandDiffs[b])
	}
	rep.SeamOverall = summarize(all)
	rep.SeamNearest = summarize(nearest)

	// 内部基线：对每个列距 2k+1 分别在图像内部均匀抽取列对，
	// 再把所有 k 的差异合并，使基线与跨缝统计使用完全相同的列距分布。
	var interior []float64
	const interiorPairsPerK = 6
	for k := 0; k < cols; k++ {
		gap := 2*k + 1
		span := g.W - 2*cols - gap
		for i := 0; i < interiorPairsPerK; i++ {
			c := cols + span*i/interiorPairsPerK
			interior = append(interior, columnEuclid(img, g, c, c+gap, rowStride*4)...)
		}
	}
	rep.Interior = summarize(interior)

	// 最近邻基线：图像内部大量相邻列（列距 1）。
	var near []float64
	const nearPairs = 64
	for i := 0; i < nearPairs; i++ {
		c := cols + 1 + (g.W-2*cols-3)*i/nearPairs
		near = append(near, columnEuclid(img, g, c, c+1, rowStride*4)...)
	}
	rep.InteriorNearest = summarize(near)
	if rep.Interior.P95 > 0 {
		rep.SeamToBaseP95 = rep.SeamOverall.P95 / rep.Interior.P95
	} else if rep.SeamOverall.P95 > 0 {
		rep.SeamToBaseP95 = math.Inf(1)
	}
	if rep.InteriorNearest.Median > 0 {
		rep.SeamToBaseMed = rep.SeamNearest.Median / rep.InteriorNearest.Median
	} else if rep.SeamNearest.Median > 0 {
		rep.SeamToBaseMed = math.Inf(1)
	}
	return rep
}

// ShiftCandidate 描述在某一列边界处「切开并回绕」后的接缝误差。
type ShiftCandidate struct {
	Shift    int     // 建议把图像左移的列数（新左边界 = 原列 Shift）
	Mean     float64 // K 对跨缝列的平均欧氏距离
	P95      float64
	Score    float64 // 相对内部梯度基线的归一化评分（1.0 = 与内部无差别）
	HighFrac float64 // 最近邻差异超过内部 P95 的行占比（全高阶跃趋近 1）
}

// ShiftSearch 在 [-maxShift,maxShift] 范围内搜索使跨缝差异最小的循环移位。
// 对候选切分点 s，比较列 s-1-k 与 s+k（模 W），共 cols 对。
func ShiftSearch(img image.Image, g Grid, maxShift, cols, rowStride int) []ShiftCandidate {
	if maxShift > g.W/2 {
		maxShift = g.W / 2
	}
	out := make([]ShiftCandidate, 0, 2*maxShift+1)
	for s := -maxShift; s <= maxShift; s++ {
		var diffs []float64
		for k := 0; k < cols; k++ {
			colA := wrapIndex(s-1-k, g.W)
			colB := wrapIndex(s+k, g.W) // 球面列距 2k+1，与 AssessSeam 一致
			diffs = append(diffs, columnEuclid(img, g, colA, colB, rowStride)...)
		}
		st := summarize(diffs)
		out = append(out, ShiftCandidate{Shift: s, Mean: st.Mean, P95: st.P95})
		// 最近邻评分只看切分点正两侧（列距 1），剔除纹理自然梯度。
		near := columnEuclid(img, g, wrapIndex(s-1, g.W), wrapIndex(s, g.W), rowStride)
		ns := summarize(near)
		out[len(out)-1].Score = ns.Median
	}
	return out
}

// FillHighFrac 依据内部 P95 阈值计算每个切分点的高差异行占比。
func FillHighFrac(cands []ShiftCandidate, img image.Image, g Grid, maxShift, rowStride int, interiorP95 float64) {
	// 阈值取内部 P95 的 3 倍与 40（显著色阶）的较大者，
	// 既能在低纹理图上识别贯穿全高的色阶，又不被细纹理梯度触发。
	threshold := 3 * interiorP95
	if threshold < 40 {
		threshold = 40
	}
	for idx := range cands {
		s := cands[idx].Shift
		near := columnEuclid(img, g, wrapIndex(s-1, g.W), wrapIndex(s, g.W), rowStride)
		high := 0
		for _, v := range near {
			if v > threshold {
				high++
			}
		}
		cands[idx].HighFrac = float64(high) / float64(len(near))
	}
}

// NormalizeScores 用内部最近邻基线给整数/亚像素候选打归一化评分。
func NormalizeScores(cands []ShiftCandidate, interiorMedian float64) {
	if interiorMedian <= 0 {
		return
	}
	for i := range cands {
		cands[i].Score = cands[i].Score / interiorMedian
	}
}

// BestShift 返回误差最小的候选。
func BestShift(cands []ShiftCandidate) ShiftCandidate {
	best := cands[0]
	for _, c := range cands[1:] {
		if c.Mean < best.Mean {
			best = c
		}
	}
	return best
}

// MinScore 返回所有切分点中最小的归一化评分。
// 该值 > 阈值意味着不存在任何干净的垂直切分点（内容接缝特征）。
func MinScore(cands []ShiftCandidate) float64 {
	m := cands[0].Score
	for _, c := range cands[1:] {
		if c.Score < m {
			m = c.Score
		}
	}
	return m
}

// SubShiftCandidate 描述一个分数像素位移（沿经度重采样）的接缝误差。
type SubShiftCandidate struct {
	Delta float64 // 像素位移，新左边界位于原列 -0.5+Delta 处
	Mean  float64
	P95   float64
	Score float64
}

// SubpixelSearch 在 [-rangePx,+rangePx] 内按步长 stepPx 搜索最优分数位移。
// 每次评估通过球面采样器对重排后的跨缝邻域做双线性采样，因此能修复
// 亚像素级网格相位错误（整数 ShiftSearch 无法表达的情形）。
func SubpixelSearch(img image.Image, g Grid, rangePx, stepPx float64, cols, rowStride int) []SubShiftCandidate {
	if stepPx <= 0 {
		stepPx = 0.1
	}
	var out []SubShiftCandidate
	for d := -rangePx; d <= rangePx+1e-9; d += stepPx {
		var diffs []float64
		for y := 0; y < g.H; y += rowStride {
			_, lat := g.LonLatOf(0, y)
			for k := 0; k < cols; k++ {
				// 新切分点两侧列中心，球面列距 2k+1，与整数搜索一致。
				lonLeft := tau * (d - float64(k) - 1) / float64(g.W)
				lonRight := tau * (d + float64(k)) / float64(g.W)
				ca := Sample(img, g, lonLeft, lat)
				cb := Sample(img, g, lonRight, lat)
				_, e := ColorDist(ca, cb)
				diffs = append(diffs, e)
			}
		}
		st := summarize(diffs)
		out = append(out, SubShiftCandidate{Delta: d, Mean: st.Mean, P95: st.P95})
		// 最近邻评分：切分点正两侧的双线性采样差异。
		lonL := tau * (d - 1) / float64(g.W)
		lonR := tau * d / float64(g.W)
		var near []float64
		for y := 0; y < g.H; y += rowStride {
			_, lat := g.LonLatOf(0, y)
			_, e := ColorDist(Sample(img, g, lonL, lat), Sample(img, g, lonR, lat))
			near = append(near, e)
		}
		out[len(out)-1].Score = summarize(near).Median
	}
	return out
}

// NormalizeSubScores 用内部最近邻基线给亚像素候选打归一化评分。
func NormalizeSubScores(cands []SubShiftCandidate, interiorMedian float64) {
	if interiorMedian <= 0 {
		return
	}
	for i := range cands {
		cands[i].Score = cands[i].Score / interiorMedian
	}
}

// BestSubShift 返回误差最小的分数位移候选。
func BestSubShift(cands []SubShiftCandidate) SubShiftCandidate {
	best := cands[0]
	for _, c := range cands[1:] {
		if c.Mean < best.Mean {
			best = c
		}
	}
	return best
}

// MinSubScore 返回所有亚像素切分点中最小的归一化评分。
func MinSubScore(cands []SubShiftCandidate) float64 {
	m := cands[0].Score
	for _, c := range cands[1:] {
		if c.Score < m {
			m = c.Score
		}
	}
	return m
}
