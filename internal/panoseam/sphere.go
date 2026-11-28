package panoseam

import (
	"image"
	"image/color"
	"math"
)

// ERP（等距柱状投影）网格约定：
// 列 c (0..W-1) 覆盖经度 lon = 2π*(c+0.5)/W；
// 行 r (0..H-1) 覆盖纬度 lat = π/2 - π*(r+0.5)/H。
// 经度方向周期为 2π，纬度方向在两极处截断。
const tau = 2 * math.Pi

// Grid 描述一张 ERP 图像的球面采样几何。
type Grid struct {
	W, H int
}

func NewGrid(w, h int) Grid { return Grid{W: w, H: h} }

// LonLatOf 返回像素中心 (x,y) 对应的经度、纬度（弧度）。
func (g Grid) LonLatOf(x, y int) (lon, lat float64) {
	lon = tau * (float64(x) + 0.5) / float64(g.W)
	lat = math.Pi/2 - math.Pi*(float64(y)+0.5)/float64(g.H)
	return lon, lat
}

// XYOf 是 LonLatOf 的逆映射，返回连续像素坐标（可越界）。
func (g Grid) XYOf(lon, lat float64) (x, y float64) {
	x = math.Mod(lon, tau)/tau*float64(g.W) - 0.5
	y = (math.Pi/2-lat)/math.Pi*float64(g.H) - 0.5
	return x, y
}

// UnitVector 把经纬度转为单位球面坐标（右手系，x 指向 lon=0，z 指向北极）。
func UnitVector(lon, lat float64) (x, y, z float64) {
	cl := math.Cos(lat)
	x = cl * math.Cos(lon)
	y = cl * math.Sin(lon)
	z = math.Sin(lat)
	return x, y, z
}

func wrapIndex(i, n int) int {
	i %= n
	if i < 0 {
		i += n
	}
	return i
}

func clamp(i, n int) int {
	if i < 0 {
		return 0
	}
	if i > n-1 {
		return n - 1
	}
	return i
}

func rgbAt(img image.Image, x, y int) [3]float64 {
	c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	return [3]float64{float64(c.R), float64(c.G), float64(c.B)}
}

// Sample 在球面坐标 (lon,lat) 处做双线性采样。
// 经度方向按 2π 周期回绕（跨越左右拼接缝），纬度方向在极点截断。
func Sample(img image.Image, g Grid, lon, lat float64) [3]float64 {
	fx, fy := g.XYOf(lon, lat)
	w, h := g.W, g.H

	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	tx := fx - float64(x0)
	ty := fy - float64(y0)

	xa, xb := wrapIndex(x0, w), wrapIndex(x0+1, w)
	ya, yb := clamp(y0, h), clamp(y0+1, h)

	c00 := rgbAt(img, xa, ya)
	c10 := rgbAt(img, xb, ya)
	c01 := rgbAt(img, xa, yb)
	c11 := rgbAt(img, xb, yb)

	var out [3]float64
	for k := 0; k < 3; k++ {
		top := c00[k]*(1-tx) + c10[k]*tx
		bot := c01[k]*(1-tx) + c11[k]*tx
		out[k] = top*(1-ty) + bot*ty
	}
	return out
}

// ColorDist 返回两个 RGB 采样值的平均逐通道差（0..255）与欧氏距离。
func ColorDist(a, b [3]float64) (meanAbs, euclid float64) {
	var sa, se float64
	for k := 0; k < 3; k++ {
		d := a[k] - b[k]
		sa += math.Abs(d)
		se += d * d
	}
	return sa / 3, math.Sqrt(se)
}

// PeriodicityError 验证纯映射恒等式 I(lon)=I(lon+2π)：
// 在规则网格上比较同一点采样于 lon 与 lon+2π（外加 k 整圈）的差异。
// 该误差只反映映射/插值实现，不含任何内容因素。
func PeriodicityError(img image.Image, g Grid, turns int) (maxEuclid, meanEuclid float64) {
	n := 0
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			lon, lat := g.LonLatOf(x, y)
			a := Sample(img, g, lon, lat)
			b := Sample(img, g, lon+tau*float64(turns), lat)
			_, e := ColorDist(a, b)
			if e > maxEuclid {
				maxEuclid = e
			}
			meanEuclid += e
			n++
		}
	}
	meanEuclid /= float64(n)
	return maxEuclid, meanEuclid
}
