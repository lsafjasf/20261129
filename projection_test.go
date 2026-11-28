package stereo360

import (
	"math"
	"testing"
)

func TestProjectionRoundTrip(t *testing.T) {
	projections := []Projection{
		{Kind: ProjectionERP, Width: 360, Height: 180},
		{Kind: ProjectionCube, Width: 128, Height: 128, Face: FacePosX},
		{Kind: ProjectionCube, Width: 128, Height: 128, Face: FaceNegY},
	}
	directions := []Vec3{
		{0, 0, 1},
		{1, 0.2, 0.1},
		{-0.3, 0.8, -0.2},
		{0.2, -0.7, 0.6},
	}
	for _, p := range projections {
		for _, dir := range directions {
			x, y, ok := p.Project(dir)
			if !ok {
				continue
			}
			if !p.InBounds(x, y) {
				continue
			}
			got, ok := p.Ray(x, y)
			if !ok {
				t.Fatalf("%v failed to cast pixel", p)
			}
			want, _ := dir.Normalize()
			if angle := math.Acos(clamp(got.Dot(want), -1, 1)); angle > 1e-7 {
				t.Fatalf("%v round trip angle=%g, want 0", p, angle)
			}
		}
	}
}

func TestCubeSeamDetection(t *testing.T) {
	front := Vec3{0, 0, 1}
	if IsCubeSeam(front, 0.01) {
		t.Fatal("front direction incorrectly classified as a seam")
	}
	seam, _ := (Vec3{1, 0, 1}).Normalize()
	if !IsCubeSeam(seam, 0.01) {
		t.Fatal("x/z face boundary not detected")
	}
	if got := CubeFaceOf(Vec3{0.2, 0.1, -1}); got != FaceNegZ {
		t.Fatalf("CubeFaceOf=-z got %v", got)
	}
}

func TestQuatRotations(t *testing.T) {
	q := QuatFromEuler(math.Pi/2, 0, 0)
	got := q.Rotate(Vec3{0, 0, 1})
	if math.Abs(got.X-1) > 1e-9 || math.Abs(got.Z) > 1e-9 {
		t.Fatalf("yaw rotation got %+v, want +X", got)
	}
	back := q.InverseRotate(got)
	if math.Abs(back.Z-1) > 1e-9 {
		t.Fatalf("inverse rotation got %+v", back)
	}
}
