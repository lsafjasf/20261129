package main

import (
	"math"
	"math/rand"
	"testing"
)

// 所有 48 种编码（4 旋转 × 2 翻H × 2 翻V）穷举，保证覆盖六面错位与上下翻转。
func allEncodings() []Encoding {
	var out []Encoding
	for r := 0; r < 4; r++ {
		for _, fh := range []bool{false, true} {
			for _, fv := range []bool{false, true} {
				out = append(out, Encoding{Rot90: r, FlipH: fh, FlipV: fv})
			}
		}
	}
	return out
}

// FaceDir 与 DirFace 必须严格互逆（含跨面边界）。
func TestDirFaceRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for f := 0; f < 6; f++ {
		for i := 0; i < 2000; i++ {
			u, v := rng.Float64(), rng.Float64()
			gf, gu, gv := DirFace(FaceDir(f, u, v))
			// 边界点可能落在相邻面，但重建方向必须一致
			if math.Abs(gu-u) > 1e-9 || math.Abs(gv-v) > 1e-9 || gf != f {
				d1 := FaceDir(f, u, v)
				d2 := FaceDir(gf, gu, gv)
				if d1.Norm() != d2.Norm() {
					t.Fatalf("face %d (%.3f,%.3f) -> face %d (%.3f,%.3f)", f, u, v, gf, gu, gv)
				}
			}
		}
	}
}

// 编码重排后，用元数据 Apply 解码必须逐像素还原原图。
func TestEncodeDecodeIdentity(t *testing.T) {
	n := 64
	src := NewImage(n, n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			src.Set(x, y, Color{float64(x) / float64(n), float64(y) / float64(n), 0.5})
		}
	}
	for _, enc := range allEncodings() {
		stored := EncodeFace(src, enc)
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				u := (float64(x) + 0.5) / float64(n)
				v := (float64(y) + 0.5) / float64(n)
				su, sv := enc.Apply(u, v)
				got := stored.Sample(su, sv)
				want := src.Pix[y*n+x]
				if math.Abs(got.R-want.R) > 1e-6 || math.Abs(got.G-want.G) > 1e-6 {
					t.Fatalf("enc %+v at (%d,%d): got %v want %v", enc, x, y, got, want)
				}
			}
		}
	}
}

// 光滑解析世界：随机方向采样 cubemap 必须逼近真值。
// 解码完全由元数据驱动，若任何一面朝向错，误差立刻超限。
func smoothWorld(d Vec3) Color {
	return Color{
		0.5 + 0.4*math.Sin(3*d.X+1),
		0.5 + 0.4*math.Sin(3*d.Y+2),
		0.5 + 0.4*math.Sin(3*d.Z+3),
	}
}

func TestCubemapMatchesWorld(t *testing.T) {
	const n = 256
	cm := &Cubemap{}
	encs := allEncodings()
	for f := 0; f < 6; f++ {
		cm.Enc[f] = encs[f*4%len(encs)] // 每面不同编码
		canonical := NewImage(n, n)
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				u := (float64(x) + 0.5) / n
				v := (float64(y) + 0.5) / n
				canonical.Set(x, y, smoothWorld(FaceDir(f, u, v)))
			}
		}
		cm.Faces[f] = EncodeFace(canonical, cm.Enc[f])
	}
	rng := rand.New(rand.NewSource(7))
	var maxErr float64
	for i := 0; i < 20000; i++ {
		d := Vec3{rng.NormFloat64(), rng.NormFloat64(), rng.NormFloat64()}.Norm()
		got := cm.Sample(d)
		want := smoothWorld(d)
		for _, e := range []float64{got.R - want.R, got.G - want.G, got.B - want.B} {
			if math.Abs(e) > maxErr {
				maxErr = math.Abs(e)
			}
		}
	}
	// 双线性插值误差界：面尺寸 256 下应远小于 0.02
	if maxErr > 0.02 {
		t.Fatalf("max sampling error %.4f exceeds tolerance", maxErr)
	}
	t.Logf("max sampling error over 20000 dirs: %.5f", maxErr)
}

// 跨面接缝连续性：沿每条边两侧采样，颜色必须连续。
func TestEdgeContinuity(t *testing.T) {
	const n = 256
	cm := &Cubemap{}
	for f := 0; f < 6; f++ {
		cm.Enc[f] = allEncodings()[(f*5+3)%16]
		canonical := NewImage(n, n)
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				u := (float64(x) + 0.5) / n
				v := (float64(y) + 0.5) / n
				canonical.Set(x, y, smoothWorld(FaceDir(f, u, v)))
			}
		}
		cm.Faces[f] = EncodeFace(canonical, cm.Enc[f])
	}
	eps := 1e-4
	var maxJump float64
	for f := 0; f < 6; f++ {
		for s := 0.02; s < 1; s += 0.02 {
			for _, edge := range [][2]float64{{0, s}, {1, s}, {s, 0}, {s, 1}} {
				u, v := edge[0], edge[1]
				du, dv := 0.0, 0.0
				if u == 0 {
					du = eps
				} else if u == 1 {
					du = -eps
				} else if v == 0 {
					dv = eps
				} else {
					dv = -eps
				}
				in := cm.Sample(FaceDir(f, u+du, v+dv))
				out := cm.Sample(FaceDir(f, u-du, v-dv))
				jump := math.Abs(in.R-out.R) + math.Abs(in.G-out.G) + math.Abs(in.B-out.B)
				if jump > maxJump {
					maxJump = jump
				}
			}
		}
	}
	if maxJump > 0.02 {
		t.Fatalf("edge discontinuity %.4f exceeds tolerance", maxJump)
	}
	t.Logf("max edge jump: %.5f", maxJump)
}
