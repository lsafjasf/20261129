package main

import (
	"bufio"
	"fmt"
	"math"
	"os"
)

type Color struct{ R, G, B float64 }

type Image struct {
	W, H int
	Pix  []Color // 行优先，v 向下
}

func NewImage(w, h int) *Image { return &Image{W: w, H: h, Pix: make([]Color, w*h)} }

func (im *Image) Set(x, y int, c Color) { im.Pix[y*im.W+x] = c }

// Sample 双线性采样，(u,v)∈[0,1]，钳制到边缘。
func (im *Image) Sample(u, v float64) Color {
	x := u*float64(im.W) - 0.5
	y := v*float64(im.H) - 0.5
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	fx := x - float64(x0)
	fy := y - float64(y0)
	clamp := func(i, n int) int {
		if i < 0 {
			return 0
		}
		if i >= n {
			return n - 1
		}
		return i
	}
	c00 := im.Pix[clamp(y0, im.H)*im.W+clamp(x0, im.W)]
	c10 := im.Pix[clamp(y0, im.H)*im.W+clamp(x0+1, im.W)]
	c01 := im.Pix[clamp(y0+1, im.H)*im.W+clamp(x0, im.W)]
	c11 := im.Pix[clamp(y0+1, im.H)*im.W+clamp(x0+1, im.W)]
	lerp := func(a, b Color, t float64) Color {
		return Color{a.R + (b.R-a.R)*t, a.G + (b.G-a.G)*t, a.B + (b.B-a.B)*t}
	}
	return lerp(lerp(c00, c10, fx), lerp(c01, c11, fx), fy)
}

// EncodeFace 用 enc 把规范面图像重排成“存储切片”：
// 存储像素 p 的内容来自规范坐标 enc.Apply 的逆，即直接按
// stored[Apply(u,v)] = canonical(u,v) 写入。
func EncodeFace(canonical *Image, enc Encoding) *Image {
	out := NewImage(canonical.W, canonical.H)
	n := canonical.W
	for y := 0; y < canonical.H; y++ {
		for x := 0; x < canonical.W; x++ {
			u := (float64(x) + 0.5) / float64(n)
			v := (float64(y) + 0.5) / float64(n)
			su, sv := enc.Apply(u, v)
			sx := int(su * float64(n))
			sy := int(sv * float64(n))
			if sx >= n {
				sx = n - 1
			}
			if sy >= n {
				sy = n - 1
			}
			out.Set(sx, sy, canonical.Pix[y*n+x])
		}
	}
	return out
}

// WritePPM 输出二进制 P6 PPM。
func (im *Image) WritePPM(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintf(w, "P6\n%d %d\n255\n", im.W, im.H)
	buf := make([]byte, 3*im.W*im.H)
	for i, c := range im.Pix {
		buf[3*i] = byte(clamp01(c.R)*255 + 0.5)
		buf[3*i+1] = byte(clamp01(c.G)*255 + 0.5)
		buf[3*i+2] = byte(clamp01(c.B)*255 + 0.5)
	}
	if _, err := w.Write(buf); err != nil {
		return err
	}
	return w.Flush()
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}
