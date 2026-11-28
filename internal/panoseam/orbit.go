package panoseam

import (
	"image"
	"math"
	"sort"
)

// OrbitReport 描述沿一条纬线（等角步长）绕球一周的连续性测量。
type OrbitReport struct {
	LatDeg float64
	Steps  int
	// 几何层：相邻采样点单位向量夹角之和及其理论值，闭合点位置漂移。
	AngleSum    float64
	AngleTheory float64
	AngleRelErr float64
	ClosePosMax float64 // |u(lon+2π)-u(lon)| 的最大值
	// 内容层：绕一周后采样颜色与起点颜色的差异。
	CloseColorMean float64
	CloseColorMax  float64
	// 运动连续性：各等角步的颜色差分。
	StepMedian    float64
	StepP95       float64
	SeamStep      float64 // 跨越 lon=0（图像左右边界）那一步的差分
	SeamStepRatio float64 // SeamStep / StepMedian
	OutlierSteps  int     // 差分超过中位数 3 倍的步数（正常纹理应接近 0）
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(p * float64(len(sorted)))
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// RunOrbit 沿纬度 lat 以 steps 个等角步绕球一周采样。
func RunOrbit(img image.Image, g Grid, lat float64, steps int) OrbitReport {
	if steps < 8 {
		steps = 8
	}
	dlon := tau / float64(steps)
	rep := OrbitReport{LatDeg: lat * 180 / math.Pi, Steps: steps}

	// 单步夹角的精确理论值（纬线小圆上的弦角）。
	cl, sl := math.Cos(lat), math.Sin(lat)
	stepAngle := math.Acos(cl*cl*math.Cos(dlon) + sl*sl)
	rep.AngleTheory = stepAngle * float64(steps)

	samples := make([][3]float64, steps)
	stepDiff := make([]float64, steps)
	var angleSum, closePosMax, closeColorSum float64

	for i := 0; i < steps; i++ {
		lon := dlon * float64(i)
		samples[i] = Sample(img, g, lon, lat)

		// 位置闭合：u(lon+2π) 与 u(lon) 的差异仅来自浮点运算。
		ux, uy, uz := UnitVector(lon, lat)
		vx, vy, vz := UnitVector(lon+tau, lat)
		dx, dy, dz := ux-vx, uy-vy, uz-vz
		if d := math.Sqrt(dx*dx + dy*dy + dz*dz); d > closePosMax {
			closePosMax = d
		}
	}

	for i := 0; i < steps; i++ {
		j := (i + 1) % steps
		lonA := dlon * float64(i)
		lonB := dlon * float64(j)
		if j == 0 {
			lonB = tau // 最后一步跨越拼接缝
		}
		ax, ay, az := UnitVector(lonA, lat)
		bx, by, bz := UnitVector(lonB, lat)
		dot := ax*bx + ay*by + az*bz
		angleSum += math.Acos(math.Max(-1, math.Min(1, dot)))

		_, e := ColorDist(samples[i], samples[j])
		stepDiff[i] = e
		if j == 0 {
			rep.SeamStep = e
		}
	}

	// 内容闭合：直接比较 I(lon) 与 I(lon+2π)。
	for i := 0; i < steps; i++ {
		lon := dlon * float64(i)
		_, e := ColorDist(samples[i], Sample(img, g, lon+tau, lat))
		closeColorSum += e
		if e > rep.CloseColorMax {
			rep.CloseColorMax = e
		}
	}

	sorted := append([]float64(nil), stepDiff...)
	sort.Float64s(sorted)
	rep.StepMedian = percentile(sorted, 0.5)
	rep.StepP95 = percentile(sorted, 0.95)
	for _, d := range stepDiff {
		if d > 3*rep.StepMedian {
			rep.OutlierSteps++
		}
	}
	if rep.StepMedian > 0 {
		rep.SeamStepRatio = rep.SeamStep / rep.StepMedian
	} else if rep.SeamStep > 0 {
		rep.SeamStepRatio = math.Inf(1)
	}
	rep.AngleSum = angleSum
	if rep.AngleTheory > 0 {
		rep.AngleRelErr = math.Abs(angleSum-rep.AngleTheory) / rep.AngleTheory
	}
	rep.CloseColorMean = closeColorSum / float64(steps)
	rep.ClosePosMax = closePosMax
	return rep
}
