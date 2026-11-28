package volcal

import "testing"

func TestMirrorAndSignEvidenceForceManualReview(t *testing.T) {
	problem := oneCameraProblem([]Vec3{
		{-0.5, -0.4, 0.2}, {0.5, -0.4, -0.1}, {0.5, 0.4, 0.3},
		{-0.5, 0.4, -0.2}, {0.0, 0.0, 0.6}, {0.2, -0.1, -0.5},
	}, true, false)
	res, err := Solve(problem)
	if err != nil {
		t.Fatal(err)
	}
	cam := res.Cameras[0]
	if cam.Status != StatusManualReview {
		t.Fatalf("status=%s, want manual_review", cam.Status)
	}
	if !hasAmbiguity(cam.Ambiguities, "mirror") || !hasAmbiguity(cam.Ambiguities, "sign") {
		t.Fatalf("ambiguities=%+v", cam.Ambiguities)
	}
	if len(res.ManualQueue) == 0 || res.ManualQueue[0].CameraID != "cam" {
		t.Fatalf("manual queue=%+v", res.ManualQueue)
	}
	if cam.Pose == nil || len(cam.Candidates) == 0 {
		t.Fatal("manual evidence must retain pose candidates for the reviewer")
	}
}

func TestRepeatedSymmetricMarkersForceManualReview(t *testing.T) {
	problem := oneCameraProblem([]Vec3{
		{-0.5, -0.5, 0}, {0.5, -0.5, 0}, {0.5, 0.5, 0}, {-0.5, 0.5, 0},
	}, false, true)
	res, err := Solve(problem)
	if err != nil {
		t.Fatal(err)
	}
	cam := res.Cameras[0]
	if cam.Status != StatusManualReview {
		t.Fatalf("status=%s ambiguities=%+v", cam.Status, cam.Ambiguities)
	}
	if !hasAmbiguity(cam.Ambiguities, "repeated_symmetry") {
		t.Fatalf("ambiguities=%+v", cam.Ambiguities)
	}
}

func TestPlanarDualPoseIsNotSilentlyChosen(t *testing.T) {
	problem := oneCameraProblem([]Vec3{
		{-0.04, -0.04, 0}, {0.04, -0.04, 0}, {0.04, 0.04, 0},
		{-0.04, 0.04, 0}, {0.012, -0.006, 0}, {-0.015, 0.018, 0},
	}, false, false)
	res, err := Solve(problem)
	if err != nil {
		t.Fatal(err)
	}
	cam := res.Cameras[0]
	if cam.Status == StatusCalibrated {
		t.Fatalf("near-degenerate planar pose was accepted: candidates=%+v", cam.Candidates)
	}
	if !hasAmbiguity(cam.Ambiguities, "mirror") && !hasAmbiguity(cam.Ambiguities, "sign") {
		t.Fatalf("ambiguities=%+v", cam.Ambiguities)
	}
}

func TestInsufficientCameraIsNotDropped(t *testing.T) {
	problem := oneCameraProblem([]Vec3{
		{-0.5, -0.4, 0.2}, {0.5, -0.4, -0.1}, {0.5, 0.4, 0.3},
	}, false, false)
	res, err := Solve(problem)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cameras) != 1 || res.Cameras[0].Status != StatusManualReview {
		t.Fatalf("result=%+v", res)
	}
	if len(res.ManualQueue) != 1 || res.ManualQueue[0].Reason != "insufficient_observations" {
		t.Fatalf("queue=%+v", res.ManualQueue)
	}
}

func TestMissingIntrinsicsStayInManualQueue(t *testing.T) {
	problem := oneCameraProblem([]Vec3{
		{-0.5, -0.4, 0.2}, {0.5, -0.4, -0.1}, {0.5, 0.4, 0.3},
		{-0.5, 0.4, -0.2}, {0.0, 0.0, 0.6}, {0.2, -0.1, -0.5},
	}, false, false)
	problem.Cameras[0].Intrinsics = nil
	problem.Cameras[0].HorizontalFOVDeg = 0
	problem.Cameras[0].Width = 0
	problem.Cameras[0].Height = 0
	res, err := Solve(problem)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cameras[0].Status != StatusManualReview {
		t.Fatalf("status=%s", res.Cameras[0].Status)
	}
	if len(res.ManualQueue) != 1 || res.ManualQueue[0].Reason != "camera_input_invalid" {
		t.Fatalf("queue=%+v", res.ManualQueue)
	}
}

func oneCameraProblem(points []Vec3, mirrored, blankSymbols bool) Problem {
	k := Intrinsics{FX: 900, FY: 900, CX: 640, CY: 360}
	pose := lookAtPose(Vec3{0, 0, -3.2}, Vec3{})
	cam := CameraInput{
		ID: "cam", Width: 1280, Height: 720,
		Intrinsics: &IntrinsicsInput{FX: k.FX, FY: k.FY, CX: k.CX, CY: k.CY},
	}
	var markers []MarkerInput
	for i, p := range points {
		id := string(rune('m' + i))
		symbol := ""
		if !blankSymbols {
			symbol = "S" + id
		}
		pos := p
		markers = append(markers, MarkerInput{ID: id, Symbol: symbol, Position: &pos})
		pix, ok := k.project(pose.cameraPoint(p))
		if !ok {
			panic("test point is not visible")
		}
		obs := Observation{Marker: id, U: pix.X, V: pix.Y, Mirrored: mirrored}
		if mirrored {
			obs.Symbol = "different-polarity"
		}
		cam.Observations = append(cam.Observations, obs)
	}
	return Problem{Markers: markers, Cameras: []CameraInput{cam}}
}

func hasAmbiguity(in []Ambiguity, kind string) bool {
	for _, a := range in {
		if a.Kind == kind && a.Blocking {
			return true
		}
	}
	return false
}
