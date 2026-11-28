package volcal

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Solve estimates all camera poses and an explicit scale gauge. Cameras that
// have no unique interpretation are still present in the result and in
// Result.ManualQueue.
func Solve(problem Problem) (Result, error) {
	if err := validateProblem(&problem); err != nil {
		return Result{}, err
	}
	opts := problem.Options.withDefaults()
	autoMarkers := fillMissingMarkers(&problem)
	mmap, err := markerMap(problem.Markers)
	if err != nil {
		return Result{}, err
	}
	markerIDs := make(map[string]bool, len(mmap))
	for id := range mmap {
		markerIDs[id] = true
	}
	result := Result{}
	result.ManualQueue = []ManualItem{}
	if len(autoMarkers) > 0 {
		result.Warnings = append(result.Warnings,
			fmt.Sprintf("created marker definitions for %d IDs that appeared only in observations", len(autoMarkers)))
	}
	result.Cameras = make([]CameraResult, len(problem.Cameras))
	for i := range problem.Cameras {
		result.Cameras[i].ID = problem.Cameras[i].ID
		result.Cameras[i].ObservationCount = len(problem.Cameras[i].Observations)
	}
	works := make([]*cameraWork, len(problem.Cameras))
	cameraErrors := make([]error, len(problem.Cameras))
	positioned := 0
	for _, m := range problem.Markers {
		if m.Position != nil {
			positioned++
		}
	}
	for i := range problem.Cameras {
		works[i], cameraErrors[i] = buildCameraWork(&problem.Cameras[i], markerIDs)
	}

	if positioned > 0 {
		solveKnownLayout(&result, works, cameraErrors, mmap, opts)
	} else {
		solveRelativeLayout(&result, works, cameraErrors, mmap, opts)
	}

	scale, factor := resolveScale(problem.Scale, mmap, result.reconstructedMarkers(), markerGauge(positioned))
	if factor != 1 {
		for i := range result.Cameras {
			if result.Cameras[i].Pose != nil {
				*result.Cameras[i].Pose = applyScale(*result.Cameras[i].Pose, factor)
			}
			for j := range result.Cameras[i].Candidates {
				result.Cameras[i].Candidates[j] = scaleCandidate(result.Cameras[i].Candidates[j], factor)
			}
		}
		for i := range result.ReconstructedMarkers {
			result.ReconstructedMarkers[i].Position = result.ReconstructedMarkers[i].Position.Scale(factor)
		}
	}
	result.Scale = scale
	if scale.Status == "unresolved" {
		result.ManualQueue = append(result.ManualQueue, ManualItem{
			Subject:         "scale",
			Reason:          "scale_unresolved",
			Detail:          scale.Detail,
			SuggestedAction: "supply a visible marker pair with a measured distance, or a verified meters_per_unit",
		})
	}

	setReferenceAndRelative(&result, problem.ReferenceCamera)
	finalizeResult(&result)
	return result, nil
}

func fillMissingMarkers(p *Problem) []string {
	known := make(map[string]bool, len(p.Markers))
	for _, m := range p.Markers {
		known[m.ID] = true
	}
	var added []string
	for i := range p.Cameras {
		for _, o := range p.Cameras[i].Observations {
			if o.Marker == "" || known[o.Marker] {
				continue
			}
			known[o.Marker] = true
			added = append(added, o.Marker)
			p.Markers = append(p.Markers, MarkerInput{ID: o.Marker, Symbol: o.Symbol})
		}
	}
	return added
}

// SolveJSON is a convenience wrapper for the command line interface.
func SolveJSON(data []byte) (Result, error) {
	var p Problem
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Result{}, fmt.Errorf("decode calibration input: %w", err)
	}
	return Solve(p)
}

func markerGauge(positioned int) string {
	if positioned > 0 {
		return "marker_units"
	}
	return "reconstruction_units"
}
