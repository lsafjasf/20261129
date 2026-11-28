package volcal

import (
	"math"
	"testing"
)

func syntheticArray() (world []Vec3, markers []MarkerInput, cams []CameraInput, poses []Pose) {
	k := Intrinsics{FX: 1050, FY: 1050, CX: 640, CY: 360}
	world = []Vec3{
		{-0.8, -0.5, 0.1}, {0.8, -0.5, -0.2}, {0.8, 0.5, 0.2}, {-0.8, 0.5, -0.1},
		{-0.5, -0.1, 0.7}, {0.4, 0.2, -0.8}, {0.0, 0.6, 0.4}, {-0.2, -0.7, 0.5},
		{0.6, 0.1, 0.6}, {-0.6, 0.3, -0.6},
	}
	centers := []Vec3{{-0.7, 0.0, -3.1}, {0.0, 0.2, -3.4}, {0.8, -0.1, -3.0}}
	for ci, center := range centers {
		pose := lookAtPose(center, Vec3{})
		poses = append(poses, pose)
		cam := CameraInput{
			ID:         string(rune('A' + ci)),
			Width:      1280,
			Height:     720,
			Intrinsics: &IntrinsicsInput{FX: k.FX, FY: k.FY, CX: k.CX, CY: k.CY},
		}
		for mi, p := range world {
			pix, ok := k.project(pose.cameraPoint(p))
			if !ok {
				panic("synthetic marker is outside the camera")
			}
			cam.Observations = append(cam.Observations, Observation{
				Marker: "m" + string(rune('0'+mi)), U: pix.X, V: pix.Y,
			})
		}
		cams = append(cams, cam)
	}
	for i := range world {
		id := "m" + string(rune('0'+i))
		markers = append(markers, MarkerInput{ID: id, Symbol: "sym" + id})
	}
	return
}

func TestRelativeReconstruction(t *testing.T) {
	_, markers, cams, poses := syntheticArray()
	res, err := Solve(Problem{Markers: markers, Cameras: cams})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Calibrated != len(cams) {
		t.Fatalf("calibrated=%d queue=%+v warnings=%v", res.Summary.Calibrated, res.ManualQueue, res.Warnings)
	}
	for i := range res.Cameras {
		if res.Cameras[i].Status != StatusCalibrated || res.Cameras[i].Pose == nil {
			continue
		}
		for j := range res.Cameras {
			if i == j || res.Cameras[j].Status != StatusCalibrated || res.Cameras[j].Pose == nil {
				continue
			}
			got := relativePose(res.Cameras[i], res.Cameras[j])
			want := relativePose(
				CameraResult{ID: "true", Pose: &poses[i]},
				CameraResult{ID: "true", Pose: &poses[j]},
			)
			if got.Rotation.AngularDistance(want.Rotation) > 1e-4 {
				t.Fatalf("relative rotation %d->%d error %.6f rad",
					i, j, got.Rotation.AngularDistance(want.Rotation))
			}
			if got.Translation.Norm() < 1e-6 {
				t.Fatal("zero baseline")
			}
		}
	}
	if len(res.ReconstructedMarkers) != 10 {
		t.Fatalf("reconstructed %d markers", len(res.ReconstructedMarkers))
	}
}

func TestRelativeReconstructionWithPixelNoise(t *testing.T) {
	_, markers, cams, poses := syntheticArray()
	for ci := range cams {
		for oi := range cams[ci].Observations {
			phase := float64(ci*31 + oi*17)
			cams[ci].Observations[oi].U += 0.4 * math.Sin(phase)
			cams[ci].Observations[oi].V += 0.4 * math.Cos(phase*1.7)
		}
	}
	res, err := Solve(Problem{Markers: markers, Cameras: cams})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Calibrated < 2 {
		t.Fatalf("calibrated=%d queue=%+v warnings=%v", res.Summary.Calibrated, res.ManualQueue, res.Warnings)
	}
	for i := range res.Cameras {
		if res.Cameras[i].Status != StatusCalibrated || res.Cameras[i].Pose == nil {
			continue
		}
		for j := range res.Cameras {
			if i == j || res.Cameras[j].Status != StatusCalibrated || res.Cameras[j].Pose == nil {
				continue
			}
			got := relativePose(res.Cameras[i], res.Cameras[j])
			want := relativePose(
				CameraResult{ID: "true", Pose: &poses[i]},
				CameraResult{ID: "true", Pose: &poses[j]},
			)
			if got.Rotation.AngularDistance(want.Rotation) > 0.01 {
				t.Fatalf("noisy relative rotation %d->%d error %.5f", i, j, got.Rotation.AngularDistance(want.Rotation))
			}
		}
	}
}

func TestScaleNeedsMetricReference(t *testing.T) {
	_, markers, cams, _ := syntheticArray()
	res, err := Solve(Problem{Markers: markers, Cameras: cams})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scale.Status != "relative" || res.Scale.FactorToMeters != nil {
		t.Fatalf("unexpected scale: %+v", res.Scale)
	}
	if res.Scale.Gauge == "" || res.Scale.Detail == "" {
		t.Fatalf("relative scale must be explicit: %+v", res.Scale)
	}
}

func TestMarkerDistanceResolvesScale(t *testing.T) {
	_, markers, cams, _ := syntheticArray()
	res, err := Solve(Problem{
		Markers: markers,
		Cameras: cams,
		Scale: &ScaleInput{
			Type:    "marker_distance",
			MarkerA: "m0",
			MarkerB: "m1",
			Meters:  1.0,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scale.Status != "resolved" {
		t.Fatalf("scale=%+v", res.Scale)
	}
	byID := res.reconstructedMarkers()
	d := byID["m0"].Sub(byID["m1"]).Norm()
	if math.Abs(d-1.0) > 1e-9 {
		t.Fatalf("scaled marker distance=%g", d)
	}
}

func TestMarkersMayBeInferredFromObservations(t *testing.T) {
	_, _, cams, _ := syntheticArray()
	res, err := Solve(Problem{Cameras: cams})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Calibrated != len(cams) || len(res.ReconstructedMarkers) != 10 {
		t.Fatalf("summary=%+v markers=%d", res.Summary, len(res.ReconstructedMarkers))
	}
}

func TestEssentialSynthetic(t *testing.T) {
	rTrue := rodrigues(Vec3{0.05, -0.12, 0.03})
	tTrue := Vec3{0.8, 0.1, 0.05}
	points := []Vec3{
		{-1, -0.5, 3}, {1, -0.5, 3.2}, {1, 0.6, 2.7}, {-1, 0.6, 3.3},
		{0, 0, 2.5}, {0.3, -0.6, 3.7}, {-0.3, 0.7, 2.9}, {0.5, 0.4, 3.1},
	}
	var x1, x2 []Vec3
	for _, p := range points {
		x1 = append(x1, Vec3{p.X / p.Z, p.Y / p.Z, 1})
		q := rTrue.MulVec(p).Add(tTrue)
		x2 = append(x2, Vec3{q.X / q.Z, q.Y / q.Z, 1})
	}
	e, err := estimateEssential(x1, x2)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sol := range decomposeEssential(e) {
		pos := 0
		var got []Vec3
		for i := range points {
			p, d1, d2, ok := triangulatePair(x1[i], x2[i], sol.R, sol.t)
			if ok && d1 > 0 && d2 > 0 {
				pos++
				got = append(got, p)
			}
		}
		if pos != len(points) {
			continue
		}
		if QuatFromMat3(sol.R).AngularDistance(QuatFromMat3(rTrue)) > 1e-4 {
			continue
		}
		if u, ok := sol.t.Unit(); ok {
			want, _ := tTrue.Unit()
			if u.Sub(want).Norm() > 1e-4 {
				continue
			}
		}
		// Translation magnitude is the unavoidable reconstruction gauge.
		// Compare the reconstructed cloud after one global scale fit.
		num, den := 0.0, 0.0
		for i := range got {
			num += got[i].Dot(points[i])
			den += got[i].Dot(got[i])
		}
		s := num / den
		for i := range got {
			if got[i].Scale(s).Sub(points[i]).Norm() > 1e-5 {
				t.Fatalf("point %d does not match after scale fit", i)
			}
		}
		found = true
	}
	if !found {
		t.Fatal("no metric-consistent essential decomposition")
	}
}

func lookAtPose(center, target Vec3) Pose {
	forward, _ := target.Sub(center).Unit()
	up := Vec3{0, 1, 0}
	right, _ := up.Cross(forward).Unit()
	down := forward.Cross(right)
	var r Mat3
	r.SetColumn(0, right)
	r.SetColumn(1, down)
	r.SetColumn(2, forward)
	return Pose{Rotation: QuatFromMat3(r), Center: center}
}
