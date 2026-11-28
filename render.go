package main

import "math"

// Cubemap 六个存储切片 + 每片编码元数据。
type Cubemap struct {
	Faces [6]*Image
	Enc   [6]Encoding
}

// Sample 给定世界方向采样：方向→(face,u,v)→按元数据解码→存储坐标。
// 整个流程由 FaceDir/DirFace 互逆保证跨面连续，不含任何人工调向。
func (c *Cubemap) Sample(d Vec3) Color {
	face, u, v := DirFace(d)
	su, sv := c.Enc[face].Apply(u, v)
	return c.Faces[face].Sample(su, sv)
}

// Camera 针孔相机：yaw 绕 +Y（世界竖直轴），pitch 绕视轴右方。
type Camera struct {
	Yaw, Pitch float64 // 弧度
	FOV        float64 // 水平视场，弧度
}

// Ray 输出像素 (px,py)（宽 w 高 h）对应的世界方向。
// 相机基向量由 yaw/pitch 解析构造：forward/right/up 正交。
func (cam Camera) Ray(px, py, w, h int) Vec3 {
	cy, sy := math.Cos(cam.Yaw), math.Sin(cam.Yaw)
	cp, sp := math.Cos(cam.Pitch), math.Sin(cam.Pitch)
	fwd := Vec3{sy * cp, sp, cy * cp}
	right := Vec3{cy, 0, -sy}
	up := Vec3{-sy * sp, cp, -cy * sp}
	// 像平面坐标：x 向右，y 向下
	ndcX := (2*(float64(px)+0.5)/float64(w) - 1) * math.Tan(cam.FOV/2)
	ndcY := (2*(float64(py)+0.5)/float64(h) - 1) * math.Tan(cam.FOV/2) * float64(h) / float64(w)
	return Vec3{
		fwd.X + ndcX*right.X - ndcY*up.X,
		fwd.Y + ndcX*right.Y - ndcY*up.Y,
		fwd.Z + ndcX*right.Z - ndcY*up.Z,
	}.Norm()
}

// Render 渲染一帧透视视图。
func Render(c *Cubemap, cam Camera, w, h int) *Image {
	img := NewImage(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c.Sample(cam.Ray(x, y, w, h)))
		}
	}
	return img
}
