package stereo360

import (
	"image"
	"image/color"
	"math"
)

type splatSample struct {
	valid   bool
	depth   float64
	r, g, b float64
	a       float64
	weight  float64
	view    int
	srcX    float64
	srcY    float64
	face    CubeFace
	seam    bool
}

// ReprojectEye resamples every view of eye into target. Each source sample is
// lifted to a world point using its radial depth and its own view center, then
// projected onto the target sphere. A depth buffer resolves overlap, so a
// cube face may legitimately extend beyond its nominal 90-degree viewport.
func ReprojectEye(eye Eye, target Target, opts Options) (*EyeProjection, error) {
	if err := target.validate(); err != nil {
		return nil, err
	}
	if len(eye.Views) == 0 {
		return nil, errf("eye %q has no views", eye.Name)
	}
	opts = opts.withDefaults()
	out := newEyeProjection(target)
	weights := make([]float32, target.Width*target.Height)
	targetProjection := Projection{Kind: ProjectionERP, Width: target.Width, Height: target.Height}
	targetInv := target.Rotation.Normalize()

	for viewIndex := range eye.Views {
		view := &eye.Views[viewIndex]
		out.ViewCenters = append(out.ViewCenters, view.Center)
		if err := view.Projection.Validate(); err != nil {
			return nil, errf("eye %q view %q: %w", eye.Name, view.Name, err)
		}
		w, h := view.Projection.Width, view.Projection.Height
		if view.Color == nil {
			return nil, errf("eye %q view %q has no color image", eye.Name, view.Name)
		}
		b := view.Color.Bounds()
		if b.Dx() != w || b.Dy() != h {
			return nil, errf("eye %q view %q image is %dx%d, projection is %dx%d",
				eye.Name, view.Name, b.Dx(), b.Dy(), w, h)
		}
		if len(view.Depth) != w*h {
			return nil, errf("eye %q view %q depth has %d samples, want %d",
				eye.Name, view.Name, len(view.Depth), w*h)
		}
		colorImage := nrgbaCopy(view.Color)
		rotation := view.Rotation.Normalize()

		for sy := 0; sy < h; sy++ {
			for sx := 0; sx < w; sx++ {
				depth := view.Depth[sy*w+sx]
				if !finitePositive(depth, opts.MinDepth) ||
					(opts.MaxDepth > 0 && depth > opts.MaxDepth) {
					continue
				}
				localDir, ok := view.Projection.Ray(float64(sx)+0.5, float64(sy)+0.5)
				if !ok {
					continue
				}
				worldDir := rotation.Rotate(localDir)
				worldPoint := view.Center.Add(worldDir.Scale(depth))
				targetPoint := targetInv.InverseRotate(worldPoint.Sub(target.Center))
				targetDepth := targetPoint.Len()
				if !finitePositive(targetDepth, opts.MinDepth) {
					continue
				}
				targetDir, ok := targetPoint.Normalize()
				if !ok {
					continue
				}
				tx, ty, ok := targetProjection.Project(targetDir)
				if !ok {
					continue
				}
				seam := view.Projection.BoundaryBand(float64(sx)+0.5, float64(sy)+0.5,
					opts.SeamBandPixels)
				face := view.Projection.Face
				if view.Projection.Kind == ProjectionERP {
					face = CubeFaceOf(localDir)
				}
				c := colorImage.NRGBAAt(sx, sy)
				depositSplat(out, weights, target, tx, ty, splatSample{
					valid:  true,
					depth:  targetDepth,
					r:      float64(c.R),
					g:      float64(c.G),
					b:      float64(c.B),
					a:      float64(c.A),
					weight: 1,
					view:   viewIndex,
					srcX:   float64(sx) + 0.5,
					srcY:   float64(sy) + 0.5,
					face:   face,
					seam:   seam,
				}, opts)
			}
		}
	}
	return out, nil
}

func depositSplat(out *EyeProjection, weights []float32, target Target, tx, ty float64, candidate splatSample, opts Options) {
	fx, fy := tx-0.5, ty-0.5
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	ax, ay := fx-float64(x0), fy-float64(y0)
	if opts.SplatRadius == 0 {
		for oy := 0; oy <= 1; oy++ {
			for ox := 0; ox <= 1; ox++ {
				weight := 1.0
				if ox == 0 {
					weight *= 1 - ax
				} else {
					weight *= ax
				}
				if oy == 0 {
					weight *= 1 - ay
				} else {
					weight *= ay
				}
				depositAt(out, weights, target, x0+ox, y0+oy, weight, candidate, opts.DepthEpsilon)
			}
		}
		return
	}
	for oy := -opts.SplatRadius; oy <= opts.SplatRadius; oy++ {
		for ox := -opts.SplatRadius; ox <= opts.SplatRadius; ox++ {
			ix, iy := x0+ox, y0+oy
			depositAt(out, weights, target, ix, iy, 1, candidate, opts.DepthEpsilon)
		}
	}
}

func depositAt(out *EyeProjection, weights []float32, target Target, ix, iy int, weight float64, candidate splatSample, epsilon float64) {
	if weight <= 0 || iy < 0 || iy >= target.Height {
		return
	}
	ix = wrapX(ix, target.Width)
	i := iy*target.Width + ix
	candidate.weight = weight
	if !out.Valid[i] {
		writeSample(out, weights, i, candidate)
		return
	}
	diff := math.Abs(out.Depth[i] - candidate.depth)
	sameSurface := diff <= epsilon*math.Max(out.Depth[i], candidate.depth)
	switch {
	case sameSurface:
		seam := out.Seam[i] || candidate.seam
		if weight > float64(weights[i]) {
			writeSample(out, weights, i, candidate)
		}
		out.Seam[i] = seam
	case candidate.depth < out.Depth[i]:
		writeSample(out, weights, i, candidate)
	}
}

func writeSample(out *EyeProjection, weights []float32, i int, s splatSample) {
	pixel := out.Image.Pix[i*4 : i*4+4]
	pixel[0] = clampByte(s.r)
	pixel[1] = clampByte(s.g)
	pixel[2] = clampByte(s.b)
	pixel[3] = clampByte(s.a)
	out.Depth[i] = s.depth
	out.Valid[i] = true
	out.SourceView[i] = int32(s.view)
	out.SourceX[i] = float32(s.srcX)
	out.SourceY[i] = float32(s.srcY)
	out.SourceFace[i] = s.face
	out.Seam[i] = s.seam
	weights[i] = float32(s.weight)
}

func wrapX(x, width int) int {
	x %= width
	if x < 0 {
		x += width
	}
	return x
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func nrgbaCopy(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
		}
	}
	return dst
}
