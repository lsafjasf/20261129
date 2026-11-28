package stereo360

import (
	"image"
	"image/color"
	"testing"
)

func syntheticProjection(w, h int, c color.NRGBA, depth float64) *EyeProjection {
	p := newEyeProjection(Target{Width: w, Height: h})
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			p.Valid[i] = true
			p.Depth[i] = depth
			p.SourceView[i] = 0
			p.Image.SetNRGBA(x, y, c)
		}
	}
	return p
}

func TestParallaxSeparatesSeamFromNormalStereo(t *testing.T) {
	left := syntheticProjection(64, 16, color.NRGBA{R: 200, G: 80, B: 20, A: 255}, 2)
	right := syntheticProjection(64, 16, color.NRGBA{R: 200, G: 80, B: 20, A: 255}, 2)
	left.ViewCenters = []Vec3{{X: -0.03}}
	right.ViewCenters = []Vec3{{X: 0.03}}

	normal, err := CheckParallax(left, right, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if normal.Stats.NormalStereo != normal.Stats.BothValid {
		t.Fatalf("identical stereo pair labels: %+v", normal.Stats)
	}

	for x := 0; x < 64; x++ {
		i := 8*64 + x
		left.Seam[i] = true
		right.Image.SetNRGBA(x, 8, color.NRGBA{R: 20, G: 20, B: 220, A: 255})
	}
	seam, err := CheckParallax(left, right, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if seam.Stats.FaceSeamMisalignment == 0 {
		t.Fatalf("seam row was not classified: %+v", seam.Stats)
	}
	for x := 0; x < 64; x++ {
		i := 8*64 + x
		if seam.Labels[i] != LabelFaceSeamMisalignment || !seam.MisalignmentMask[i] {
			t.Fatalf("seam pixel %d label=%v", x, seam.Labels[i])
		}
	}
}

func TestMaskImage(t *testing.T) {
	mask := []bool{true, false, false, true}
	img := MaskImage(mask, 2, 2)
	if _, ok := img.(*image.NRGBA); !ok {
		t.Fatalf("MaskImage returned %T", img)
	}
}
