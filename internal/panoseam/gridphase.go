package panoseam

import (
	"image"
	"math"
)

// PhaseReport 描述 ERP 网格的半像素相位误差估计。
type PhaseReport struct {
	EstimatedShiftPx float64 // 估计的经度方向网格位移（像素，0=标准半像素约定）
	MeanFitErr       float64 // 最小二乘拟合残差（颜色欧氏距离量级）
	ResidualAtZero   float64 // 标准约定（shift=0）处的残差
	ResidualAtBest   float64 // 最优位移处的残差
}

// SphereModel 是 lon 的 2π 周期参照纹理（合成真值或外部模型）。
type SphereModel func(lon, lat float64) [3]float64

// EstimateGridPhase 在给定周期参照模型下反推图像的网格相位。
// 对每个候选 shift，在标准像素中心 lon_c 处用图像（按 shift 修正后
// 的经度）采样，并与模型在 lon_c 的值比较；残差最小的 shift 即
// 图像实际网格相对标准半像素约定的位移。
func EstimateGridPhase(img image.Image, g Grid, rangePx, stepPx float64, rowStride int, model SphereModel) PhaseReport {
	type pt struct {
		lon, lat float64
	}
	var pts []pt
	for y := 0; y < g.H; y += rowStride {
		for x := 0; x < g.W; x += 2 {
			lon, lat := g.LonLatOf(x, y)
			pts = append(pts, pt{lon: lon, lat: lat})
		}
	}

	rep := PhaseReport{}
	best := math.Inf(1)
	for shift := -rangePx; shift <= rangePx+1e-9; shift += stepPx {
		var sum float64
		for _, p := range pts {
			lon := p.lon - tau*shift/float64(g.W)
			got := Sample(img, g, lon, p.lat)
			_, e := ColorDist(got, model(p.lon, p.lat))
			sum += e
		}
		rms := math.Sqrt(sum / float64(len(pts)))
		if math.Abs(shift) < 1e-12 {
			rep.ResidualAtZero = rms
		}
		if rms < best {
			best = rms
			rep.EstimatedShiftPx = shift
			rep.MeanFitErr = rms
		}
	}
	rep.ResidualAtBest = best
	return rep
}
