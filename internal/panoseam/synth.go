package panoseam

import (
	"image"
	"math"
)

// Scenario 是用于自验证的合成 ERP 场景。
type Scenario struct {
	Name       string
	Img        *image.NRGBA
	Grid       Grid
	ExpectKind string // "ok" | "grid" | "content"
	Model      func(lon, lat float64) [3]float64
}

// periodicColor 是 lon 的 2π 周期、lat 平滑的低频球面纹理，
// 内部相邻列梯度小而平稳，便于把接缝阶跃与正常纹理区分开。
func periodicColor(lon, lat float64) (r, g, b uint8) {
	// 细纹理全景：高频项主导，正常网格下严格 2π 周期；
	// 半像素网格相位错误会在接缝处放大高频分量的相位差，
	// 而该相位差可通过亚像素球面重采样精确消除。
	rf := 128 + 40*math.Sin(20*lon) + 25*math.Sin(33*lon+lat) + 15*math.Sin(3*lon)
	gf := 128 + 40*math.Cos(20*lon+0.6) + 25*math.Sin(33*lon+2*lat) + 15*math.Cos(2*lat)
	bf := 128 + 40*math.Sin(20*lon+1.2) + 25*math.Cos(33*lon-lat+0.8) + 15*math.Sin(5*lon)
	return clamp8(rf), clamp8(gf), clamp8(bf)
}

// fineColor 是更高频的 2π 周期细纹理，用于让半像素网格相位错误
// 在左右拼接处形成可被像素统计检出的垂直跳线。
func fineColor(lon, lat float64) (r, g, b uint8) {
	rf := 128 + 55*math.Sin(60*lon) + 20*math.Sin(97*lon+lat)
	gf := 128 + 55*math.Cos(60*lon+0.6) + 20*math.Sin(97*lon+2*lat)
	bf := 128 + 55*math.Sin(60*lon+1.2) + 20*math.Cos(97*lon-lat)
	return clamp8(rf), clamp8(gf), clamp8(bf)
}

// FineModel 是细纹理的 2π 周期参照模型。
func FineModel(lon, lat float64) [3]float64 {
	r, g, b := fineColor(lon, lat)
	return [3]float64{float64(r), float64(g), float64(b)}
}

// PeriodicModel 是合成纹理的 2π 周期参照模型（相位拟合的真值）。
func PeriodicModel(lon, lat float64) [3]float64 {
	r, g, b := periodicColor(lon, lat)
	return [3]float64{float64(r), float64(g), float64(b)}
}

func clamp8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func newNRGBA(w, h int) *image.NRGBA {
	return image.NewNRGBA(image.Rect(0, 0, w, h))
}

func setPx(img *image.NRGBA, x, y int, r, g, b uint8) {
	i := img.PixOffset(x, y)
	img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, b, 255
}

// BuildScenarios 构造三类合成全景：
// ok      —— 正确网格采样的周期纹理，无跳线；
// grid    —— 网格缺少半像素相位，边界呈亚像素错位（可重采样修复）；
// content —— 右半球色调断裂，内容不构成 2π 周期（平移无法修复）。
func BuildScenarios(w, h int) []Scenario {
	g := NewGrid(w, h)

	ok := newNRGBA(w, h)
	grid := newNRGBA(w, h)
	content := newNRGBA(w, h)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, lat := g.LonLatOf(x, y)
			lonCorrect := tau * (float64(x) + 0.5) / float64(w)
			lonShifted := tau * float64(x) / float64(w) // 半像素相位错误

			r1, g1, b1 := periodicColor(lonCorrect, lat)
			setPx(ok, x, y, r1, g1, b1)

			r2, g2, b2 := fineColor(lonShifted, lat)
			setPx(grid, x, y, r2, g2, b2)

			r3, g3, b3 := r1, g1, b1
			// 内容接缝：右半球的经度被非线性压缩（两段不同全景强行
			// 拼接的典型形态）。扭曲破坏了全局 2π 周期一致性，使得
			// 任意垂直切分点两侧都找不到统计匹配，平移无法修复，
			// 只能通过补绘/融合处理。
			lon, _ := g.LonLatOf(x, y)
			if lon >= math.Pi {
				warped := math.Pi + 1.7*(lon-math.Pi)
				r3, g3, b3 = periodicColor(warped, lat)
				r3 = clamp8(float64(r3) + 35)
			}
			setPx(content, x, y, r3, g3, b3)
		}
	}

	return []Scenario{
		{Name: "ideal_periodic", Img: ok, Grid: g, ExpectKind: "ok", Model: PeriodicModel},
		{Name: "subpixel_grid_offset", Img: grid, Grid: g, ExpectKind: "grid", Model: FineModel},
		{Name: "content_seam", Img: content, Grid: g, ExpectKind: "content", Model: PeriodicModel},
	}
}
