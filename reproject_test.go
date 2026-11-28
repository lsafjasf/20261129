package stereo360

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestReprojectIdentity(t *testing.T) {
	p := Projection{Kind: ProjectionERP, Width: 64, Height: 32}
	view := constantView("left", p, Vec3{}, 2, color.NRGBA{R: 12, G: 120, B: 230, A: 255})
	target := Target{Width: 64, Height: 32}
	got, err := ReprojectEye(Eye{Name: "left", Views: []View{view}}, target, Options{SplatRadius: 1})
	if err != nil {
		t.Fatal(err)
	}
	valid := 0
	for i := range got.Valid {
		if !got.Valid[i] {
			continue
		}
		valid++
		if math.Abs(got.Depth[i]-2) > 1e-9 {
			t.Fatalf("pixel %d depth=%g want 2", i, got.Depth[i])
		}
		if got.Image.Pix[i*4] != 12 || got.Image.Pix[i*4+1] != 120 || got.Image.Pix[i*4+2] != 230 {
			t.Fatalf("pixel %d color=%v", i, got.Image.Pix[i*4:i*4+4])
		}
	}
	if valid < len(got.Valid)*95/100 {
		t.Fatalf("identity reprojection valid=%d/%d", valid, len(got.Valid))
	}
}

func TestNearObjectAtFaceEdgeReprojectsAsNormalStereo(t *testing.T) {
	const w, h = 256, 128
	p := Projection{Kind: ProjectionERP, Width: w, Height: h}
	leftCenter := Vec3{X: -0.032}
	rightCenter := Vec3{X: 0.032}
	sphere := Vec3{X: 0.25, Z: 0.30}
	left := sphereView("left", p, leftCenter, sphere, 0.12)
	right := sphereView("right", p, rightCenter, sphere, 0.12)
	target := Target{Width: w, Height: h, Center: Vec3{}}
	opts := Options{SplatRadius: 1, SeamBandPixels: 3}
	a, err := InspectParallax(Eye{Name: "left", Views: []View{left}}, Eye{Name: "right", Views: []View{right}}, target, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats: %+v", a.Stats)
	var maxSeamColor, maxSeamDepth float64
	for i, label := range a.Labels {
		if label == LabelFaceSeamMisalignment {
			maxSeamColor = math.Max(maxSeamColor, a.ColorDelta[i])
			maxSeamDepth = math.Max(maxSeamDepth, a.DepthDelta[i])
		}
	}
	t.Logf("false seam residual color=%g depth=%g", maxSeamColor, maxSeamDepth)
	if a.Stats.NormalStereo == 0 {
		t.Fatal("expected valid normal stereo pixels")
	}
	if a.Stats.MaxParallaxPx < 2 {
		t.Fatalf("near-edge object parallax too small: %g", a.Stats.MaxParallaxPx)
	}
	if a.Stats.FaceSeamMisalignment != 0 {
		t.Fatalf("geometrically correct pair produced %d seam misalignments", a.Stats.FaceSeamMisalignment)
	}
}

func TestUnrecoverableOcclusionMask(t *testing.T) {
	const w, h = 64, 32
	p := Projection{Kind: ProjectionERP, Width: w, Height: h}
	left := constantView("left", p, Vec3{X: -0.01}, 2, color.NRGBA{R: 200, G: 20, B: 20, A: 255})
	right := constantView("right", p, Vec3{X: 0.01}, 2, color.NRGBA{R: 20, G: 20, B: 200, A: 255})
	for y := 12; y < 20; y++ {
		for x := 18; x < 28; x++ {
			left.Depth[y*w+x] = 0
			right.Depth[y*w+x] = 0
		}
	}
	a, err := InspectParallax(Eye{Name: "left", Views: []View{left}}, Eye{Name: "right", Views: []View{right}},
		Target{Width: w, Height: h}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if a.Stats.Unrecoverable == 0 {
		t.Fatal("expected an unrecoverable occlusion mask")
	}
	found := false
	for i, bit := range a.OcclusionMask {
		if bit&OcclusionUnrecoverable == 0 {
			continue
		}
		found = true
		if a.Labels[i] != LabelOccluded || !a.UnrecoverableMask[i] {
			t.Fatalf("unrecoverable pixel %d has label=%v mask=%v", i, a.Labels[i], a.UnrecoverableMask[i])
		}
	}
	if !found {
		t.Fatal("unrecoverable bit missing")
	}
}

func TestSixFaceCubePairReprojectsToCommonSphere(t *testing.T) {
	const faceSize = 48
	faces := []CubeFace{FacePosX, FaceNegX, FacePosY, FaceNegY, FacePosZ, FaceNegZ}
	leftCenter := Vec3{X: -0.032}
	rightCenter := Vec3{X: 0.032}
	sphere := Vec3{X: 0.2, Z: 1.2}
	left := stereo360EyeForFaces(faces, faceSize, leftCenter, sphere)
	right := stereo360EyeForFaces(faces, faceSize, rightCenter, sphere)
	target := Target{Width: 128, Height: 64}
	a, err := InspectParallax(left, right, target, Options{SplatRadius: 1, SeamBandPixels: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cube stats: %+v", a.Stats)
	if a.Stats.BothValid < 100 {
		t.Fatalf("too few overlapping cube pixels: %+v", a.Stats)
	}
	if a.Stats.NormalStereo < a.Stats.BothValid*3/4 {
		t.Fatalf("too few normal stereo pixels: %+v", a.Stats)
	}
}

func TestReprojectedSeamColorMisregistration(t *testing.T) {
	const w, h = 128, 64
	p := Projection{Kind: ProjectionERP, Width: w, Height: h}
	left := constantView("left", p, Vec3{}, 2, color.NRGBA{R: 90, G: 90, B: 90, A: 255})
	right := constantView("right", p, Vec3{}, 2, color.NRGBA{R: 90, G: 90, B: 90, A: 255})
	leftColor := left.Color.(*image.NRGBA)
	rightColor := right.Color.(*image.NRGBA)
	for y := 0; y < h; y++ {
		leftColor.SetNRGBA(80, y, color.NRGBA{R: 240, G: 20, B: 20, A: 255})
		rightColor.SetNRGBA(79, y, color.NRGBA{R: 240, G: 20, B: 20, A: 255})
	}
	a, err := InspectParallax(Eye{Name: "left", Views: []View{left}}, Eye{Name: "right", Views: []View{right}},
		Target{Width: w, Height: h}, Options{SeamBandPixels: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("misregistration stats: %+v", a.Stats)
	if a.Stats.FaceSeamMisalignment == 0 {
		t.Fatalf("seam color misregistration was not detected: %+v", a.Stats)
	}
}

func stereo360EyeForFaces(faces []CubeFace, size int, center, sphere Vec3) Eye {
	eye := Eye{}
	for _, face := range faces {
		p := Projection{Kind: ProjectionCube, Width: size, Height: size, Face: face}
		v := sphereView(face.String(), p, center, sphere, 0.3)
		eye.Views = append(eye.Views, v)
	}
	return eye
}
