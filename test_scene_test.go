package stereo360

import (
	"image"
	"image/color"
	"math"
)

func sphereView(name string, p Projection, center, sphere Vec3, radius float64) View {
	img := image.NewNRGBA(image.Rect(0, 0, p.Width, p.Height))
	depth := make([]float64, p.Width*p.Height)
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			dir, _ := p.Ray(float64(x)+0.5, float64(y)+0.5)
			oc := sphere.Sub(center)
			b := dir.Dot(oc)
			disc := b*b - (oc.Dot(oc) - radius*radius)
			i := y*p.Width + x
			if disc < 0 {
				continue
			}
			tHit := b - math.Sqrt(disc)
			if tHit <= 0 {
				continue
			}
			depth[i] = tHit
			point := center.Add(dir.Scale(tHit))
			n, _ := point.Sub(sphere).Normalize()
			light, _ := (Vec3{-0.4, 0.7, -0.6}).Normalize()
			shade := uint8(45 + 180*math.Max(0, n.Dot(light)))
			c := color.NRGBA{R: shade, G: uint8(90 + shade/3), B: uint8(150 - shade/3), A: 255}
			img.SetNRGBA(x, y, c)
		}
	}
	return View{Name: name, Projection: p, Center: center, Color: img, Depth: depth}
}

func constantView(name string, p Projection, center Vec3, depth float64, c color.NRGBA) View {
	img := image.NewNRGBA(image.Rect(0, 0, p.Width, p.Height))
	d := make([]float64, p.Width*p.Height)
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			img.SetNRGBA(x, y, c)
			d[y*p.Width+x] = depth
		}
	}
	return View{Name: name, Projection: p, Center: center, Color: img, Depth: d}
}
