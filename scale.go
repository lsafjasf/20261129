package volcal

import (
	"fmt"
)

func resolveScale(in *ScaleInput, mmap map[string]*MarkerInput, reconstructed map[string]Vec3, fallbackGauge string) (ScaleResult, float64) {
	if fallbackGauge == "" {
		fallbackGauge = "reconstruction_units"
	}
	if in == nil || in.Type == "" || in.Type == "none" {
		return ScaleResult{
			Status: "relative",
			Mode:   "none",
			Gauge:  fallbackGauge,
			Detail: "no metric reference was supplied; poses and distances remain in the reconstruction/marker coordinate units",
		}, 1
	}
	mode := in.Type
	switch mode {
	case "marker_distance", "distance":
		actual := in.Meters
		if actual <= 0 {
			actual = in.KnownDistance
		}
		if in.MarkerA == "" || in.MarkerB == "" || actual <= 0 {
			return unresolvedScale(mode, "marker_distance needs marker_a, marker_b and a positive meters/known_distance value"), 1
		}
		a, okA := markerPosition(in.MarkerA, mmap, reconstructed)
		b, okB := markerPosition(in.MarkerB, mmap, reconstructed)
		if !okA || !okB {
			return unresolvedScale(mode, "one or both scale-reference markers have no known or reconstructed 3D position"), 1
		}
		estimated := a.Sub(b).Norm()
		if estimated < 1e-12 {
			return unresolvedScale(mode, "scale-reference markers coincide"), 1
		}
		factor := actual / estimated
		value := estimated
		return ScaleResult{
			Status:         "resolved",
			Mode:           "marker_distance",
			FactorToMeters: &factor,
			EstimatedValue: &value,
			MarkerA:        in.MarkerA,
			MarkerB:        in.MarkerB,
			Gauge:          "meters",
			Detail: fmt.Sprintf("scale reference is %.9g reconstruction units; converted to %.9g m",
				estimated, actual),
		}, factor
	case "meters_per_unit", "unit", "fixed":
		value := in.MetersPerUnit
		if value <= 0 {
			value = in.Meters
		}
		if value <= 0 {
			return unresolvedScale(mode, "meters_per_unit must be positive"), 1
		}
		return ScaleResult{
			Status:         "resolved",
			Mode:           "meters_per_unit",
			FactorToMeters: &value,
			Gauge:          "meters",
			Detail:         fmt.Sprintf("one reconstruction unit equals %.9g m", value),
		}, value
	default:
		return unresolvedScale(mode, "unknown scale type; supported: marker_distance, meters_per_unit, none"), 1
	}
}

func markerPosition(id string, mmap map[string]*MarkerInput, reconstructed map[string]Vec3) (Vec3, bool) {
	if m := mmap[id]; m != nil && m.Position != nil {
		return *m.Position, true
	}
	p, ok := reconstructed[id]
	return p, ok
}

func unresolvedScale(mode, detail string) ScaleResult {
	return ScaleResult{
		Status: "unresolved",
		Mode:   mode,
		Gauge:  "unknown",
		Detail: detail,
	}
}

func applyScale(p Pose, s float64) Pose {
	if s == 0 || !isFinite(s) {
		s = 1
	}
	p.Center = p.Center.Scale(s)
	return p
}

func scaleCandidate(c PoseCandidate, s float64) PoseCandidate {
	c.Pose = applyScale(c.Pose, s)
	return c
}

func relativePose(ref CameraResult, cam CameraResult) *RelativePose {
	if ref.Pose == nil || cam.Pose == nil {
		return nil
	}
	rrel := cam.Pose.Rotation.Conjugate().Mat3().Mul(ref.Pose.Rotation.Mat3())
	trel := cam.Pose.Rotation.Conjugate().Rotate(ref.Pose.Center.Sub(cam.Pose.Center))
	return &RelativePose{
		ReferenceCamera: ref.ID,
		Rotation:        QuatFromMat3(rrel),
		Translation:     trel,
	}
}
