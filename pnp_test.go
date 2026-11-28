package volcal

import (
	"math"
	"testing"
)

func TestPnPPlanarAndNonPlanar(t *testing.T) {
	k := Intrinsics{FX: 900, FY: 900, CX: 640, CY: 360}
	planes := [][]Vec3{
		{{-0.5, -0.3, 0}, {0.5, -0.3, 0}, {0.5, 0.3, 0}, {-0.5, 0.3, 0}, {0, 0, 0}, {0.2, -0.1, 0}},
		{{-0.5, -0.3, -0.2}, {0.5, -0.3, 0.1}, {0.5, 0.3, -0.1}, {-0.5, 0.3, 0.2}, {0, 0, 0.3}, {0.2, -0.1, -0.2}},
	}
	for _, world := range planes {
		pose := Pose{Rotation: Quat{W: 1}, Center: Vec3{0.1, -0.1, -3}}
		var corr []correspondence
		for i, p := range world {
			pc := pose.cameraPoint(p)
			pix, ok := k.project(pc)
			if !ok {
				t.Fatal("synthetic point is not visible")
			}
			b, _ := k.normalized(pix)
			corr = append(corr, correspondence{
				marker: string(rune('a' + i)), world: p, pixel: pix, bearing: b, confidence: 1, weight: 1,
			})
		}
		opts := Options{}.withDefaults()
		cands, err := solvePnPCandidates(corr, k, opts)
		if err != nil {
			t.Fatal(err)
		}
		best := cands[0]
		if !best.Plausible || best.RMSPX > 1e-4 {
			t.Fatalf("best candidate not plausible: %+v", best)
		}
		if best.Pose.Center.Sub(pose.Center).Norm() > 1e-4 {
			t.Fatalf("center %.6f, want %.6f", best.Pose.Center, pose.Center)
		}
		if best.Pose.Rotation.AngularDistance(pose.Rotation) > 1e-4 {
			t.Fatalf("rotation error %.6f", best.Pose.Rotation.AngularDistance(pose.Rotation))
		}
		if math.Abs(best.Pose.Center.Z-pose.Center.Z) > 1e-4 {
			t.Fatal("depth sign error")
		}
	}
}
