package main

import (
	"fmt"
	"math"
	"path/filepath"
)

// WorldColor 解析式“世界”：方向→颜色。
// 含轴向色标、经线网格和极点标记，任何朝向错误都会肉眼可见。
func WorldColor(d Vec3) Color {
	d = d.Norm()
	// 基础渐变：随高度由深蓝到暖色
	t := 0.5 + 0.5*d.Y
	c := Color{0.15 + 0.55*t, 0.25 + 0.35*t, 0.55 - 0.35*t}
	// 经线网格（每 30°），便于检查跨面接缝
	lon := math.Atan2(d.X, d.Z)
	lat := math.Asin(d.Y)
	grid := func(x float64) bool {
		m := math.Mod(x+math.Pi/12, math.Pi/6) - math.Pi/12
		return math.Abs(m) < 0.012
	}
	if grid(lon) || grid(lat) {
		c = Color{0.9, 0.9, 0.9}
	}
	// 轴标记：+X 红、+Z 绿、+Y 亮斑（天顶）
	mark := func(axis Vec3, m Color) {
		dot := d.X*axis.X + d.Y*axis.Y + d.Z*axis.Z
		if dot > 0.995 {
			c = m
		}
	}
	mark(Vec3{1, 0, 0}, Color{1, 0.1, 0.1})
	mark(Vec3{-1, 0, 0}, Color{0.6, 0.1, 0.6})
	mark(Vec3{0, 0, 1}, Color{0.1, 0.9, 0.1})
	mark(Vec3{0, 0, -1}, Color{0.1, 0.4, 0.9})
	mark(Vec3{0, 1, 0}, Color{1, 1, 0.6})
	mark(Vec3{0, -1, 0}, Color{0.2, 0.2, 0.2})
	return c
}

// 六个面故意使用互不相同的编码朝向：旋转 + 水平/垂直翻转全覆盖。
var sliceEncodings = [6]Encoding{
	{},                      // +X 原样
	{Rot90: 1},              // -X 顺时针 90°
	{Rot90: 2, FlipV: true}, // +Y 180° + 上下翻转
	{FlipH: true},           // -Y 水平镜像
	{Rot90: 3, FlipH: true}, // +Z 逆时针 90° + 镜像
	{Rot90: 2},              // -Z 180°
}

func buildCubemap(faceSize int) *Cubemap {
	cm := &Cubemap{Enc: sliceEncodings}
	for f := 0; f < 6; f++ {
		canonical := NewImage(faceSize, faceSize)
		for y := 0; y < faceSize; y++ {
			for x := 0; x < faceSize; x++ {
				u := (float64(x) + 0.5) / float64(faceSize)
				v := (float64(y) + 0.5) / float64(faceSize)
				canonical.Set(x, y, WorldColor(FaceDir(f, u, v)))
			}
		}
		cm.Faces[f] = EncodeFace(canonical, sliceEncodings[f])
	}
	return cm
}

func main() {
	cm := buildCubemap(512)
	views := []struct {
		name       string
		yaw, pitch float64
	}{
		{"front", 0, 0},                  // 朝 +Z
		{"right", math.Pi / 2, 0},        // 朝 +X
		{"back", math.Pi, 0},             // 朝 -Z
		{"left", -math.Pi / 2, 0},        // 朝 -X
		{"up", 0, math.Pi / 2},           // 天顶
		{"down", 0, -math.Pi / 2},        // 地底
		{"seam_px_pz", math.Pi / 4, 0.2}, // 正对 +X/+Z 接缝
		{"seam_py_pz", 0.3, math.Pi / 4}, // 正对 +Y/+Z 接缝
	}
	for _, vw := range views {
		img := Render(cm, Camera{Yaw: vw.yaw, Pitch: vw.pitch, FOV: math.Pi / 2}, 640, 480)
		out := filepath.Join("out", vw.name+".ppm")
		if err := img.WritePPM(out); err != nil {
			fmt.Println("write", out, err)
			continue
		}
		fmt.Println("wrote", out)
	}
}
