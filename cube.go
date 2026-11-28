package main

import "math"

// 六个面的规范编号（OpenGL/DirectX 顺序）。
const (
	FacePosX = iota // 0
	FaceNegX        // 1
	FacePosY        // 2
	FaceNegY        // 3
	FacePosZ        // 4
	FaceNegZ        // 5
)

var FaceNames = [6]string{"+X", "-X", "+Y", "-Y", "+Z", "-Z"}

type Vec3 struct{ X, Y, Z float64 }

func (v Vec3) Norm() Vec3 {
	l := math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z)
	return Vec3{v.X / l, v.Y / l, v.Z / l}
}

// FaceDir 把 (face, u, v) 映射到单位方向向量。
// u 向右、v 向下，取值 [0,1]。这是唯一的“事实来源”，
// 逆向映射 DirFace 必须是它的严格逆，保证跨面连续。
func FaceDir(face int, u, v float64) Vec3 {
	a := 2*u - 1
	b := 2*v - 1
	var d Vec3
	switch face {
	case FacePosX:
		d = Vec3{1, -a, -b}
	case FaceNegX:
		d = Vec3{-1, a, -b}
	case FacePosY:
		d = Vec3{a, 1, b}
	case FaceNegY:
		d = Vec3{a, -1, -b}
	case FacePosZ:
		d = Vec3{a, -b, 1}
	case FaceNegZ:
		d = Vec3{-a, -b, -1}
	}
	return d.Norm()
}

// DirFace 是 FaceDir 的逆：主轴定面，剩余两轴反解 (u,v)。
func DirFace(d Vec3) (face int, u, v float64) {
	ax, ay, az := math.Abs(d.X), math.Abs(d.Y), math.Abs(d.Z)
	switch {
	case ax >= ay && ax >= az:
		if d.X > 0 {
			face = FacePosX
			u = 0.5 * (1 - d.Y/ax)
			v = 0.5 * (1 - d.Z/ax)
		} else {
			face = FaceNegX
			u = 0.5 * (1 + d.Y/ax)
			v = 0.5 * (1 - d.Z/ax)
		}
	case ay >= ax && ay >= az:
		if d.Y > 0 {
			face = FacePosY
			u = 0.5 * (1 + d.X/ay)
			v = 0.5 * (1 + d.Z/ay)
		} else {
			face = FaceNegY
			u = 0.5 * (1 + d.X/ay)
			v = 0.5 * (1 - d.Z/ay)
		}
	default:
		if d.Z > 0 {
			face = FacePosZ
			u = 0.5 * (1 + d.X/az)
			v = 0.5 * (1 - d.Y/az)
		} else {
			face = FaceNegZ
			u = 0.5 * (1 - d.X/az)
			v = 0.5 * (1 - d.Y/az)
		}
	}
	return face, u, v
}
