package volcal

import (
	"fmt"
	"sort"
	"strings"
)

func solveKnownLayout(result *Result, works []*cameraWork, cameraErrors []error, mmap map[string]*MarkerInput, opts Options) {
	for i, cw := range works {
		cr := &result.Cameras[i]
		if cameraErrors[i] != nil {
			manualCamera(cr, result, "camera_input_invalid", cameraErrors[i].Error(), "correct intrinsics or marker references and rerun")
			continue
		}
		cr.Intrinsics = &cw.k
		corr := buildCorrespondences(cw, mmap)
		cr.UsedMarkers = correspondenceMarkers(corr)
		required := 4
		world := make([]Vec3, len(corr))
		for j := range corr {
			world[j] = corr[j].world
		}
		if len(world) >= 6 && !isCoplanar(world, opts.PlanarityTolerance) {
			required = 6
		}
		if opts.MinObservations > required {
			required = opts.MinObservations
		}
		if len(corr) < required {
			manualCamera(cr, result, "insufficient_observations",
				fmt.Sprintf("only %d positioned marker observations are usable; at least %d are required", len(corr), required),
				"add marker detections or supply 3D positions for more visible markers")
			continue
		}
		cands, err := solvePnPCandidates(corr, cw.k, opts)
		if err != nil {
			manualCamera(cr, result, "solver_failed", err.Error(), "inspect marker geometry and correspondences")
			continue
		}
		ambiguities := detectAmbiguities(cw, corr, cands, mmap, opts)
		cr.Candidates = append([]PoseCandidate(nil), cands...)
		cr.Ambiguities = ambiguities
		best := cands[0]
		cr.RMSPX = best.RMSPX
		if best.Plausible {
			p := best.Pose
			cr.Pose = &p
		}
		blocking := blockingAmbiguities(ambiguities)
		switch {
		case !best.Plausible:
			manualCamera(cr, result, "no_plausible_pose",
				fmt.Sprintf("best candidate has rms %.3f px and %d/%d positive-depth points", best.RMSPX, best.PositiveDepth, len(corr)),
				"verify marker coordinates, intrinsics and outlier detections")
		case len(blocking) > 0:
			cr.Status = StatusManualReview
			result.ManualQueue = append(result.ManualQueue, manualItem(
				cr.ID, "pose_ambiguous", ambiguityDetail(blocking), "choose a candidate or add a non-coplanar/marker-unique view",
				candidateIDs(cands)))
		default:
			cr.Status = StatusCalibrated
		}
	}
}

func correspondenceMarkers(corr []correspondence) []string {
	out := make([]string, len(corr))
	for i := range corr {
		out[i] = corr[i].marker
	}
	return uniqueStrings(out)
}

func blockingAmbiguities(in []Ambiguity) []Ambiguity {
	var out []Ambiguity
	for _, a := range in {
		if a.Blocking {
			out = append(out, a)
		}
	}
	return out
}

func ambiguityDetail(in []Ambiguity) string {
	var parts []string
	for _, a := range in {
		parts = append(parts, a.Kind+": "+a.Message)
	}
	return strings.Join(parts, "; ")
}

func candidateIDs(in []PoseCandidate) []string {
	out := make([]string, len(in))
	for i := range in {
		out[i] = in[i].ID
	}
	return out
}

func manualCamera(cr *CameraResult, result *Result, reason, detail, action string) {
	cr.Status = StatusManualReview
	result.ManualQueue = append(result.ManualQueue, manualItem(cr.ID, reason, detail, action, candidateIDs(cr.Candidates)))
}

func setReferenceAndRelative(result *Result, requested string) {
	ref := -1
	if requested != "" {
		for i := range result.Cameras {
			if result.Cameras[i].ID == requested {
				if result.Cameras[i].Pose != nil && result.Cameras[i].Status == StatusCalibrated {
					ref = i
				}
				break
			}
		}
		if ref < 0 {
			result.Warnings = append(result.Warnings, fmt.Sprintf("requested reference camera %q is not uniquely calibrated", requested))
		}
	}
	if ref < 0 {
		bestRMS := 0.0
		for i := range result.Cameras {
			c := &result.Cameras[i]
			if c.Status != StatusCalibrated || c.Pose == nil {
				continue
			}
			if ref < 0 || c.RMSPX < bestRMS {
				ref = i
				bestRMS = c.RMSPX
			}
		}
	}
	if ref < 0 {
		for i := range result.Cameras {
			if result.Cameras[i].Pose != nil {
				ref = i
				break
			}
		}
	}
	if ref < 0 {
		return
	}
	result.ReferenceCamera = result.Cameras[ref].ID
	for i := range result.Cameras {
		result.Cameras[i].Relative = relativePose(result.Cameras[ref], result.Cameras[i])
	}
}

func finalizeResult(result *Result) {
	result.Summary = Summary{CameraCount: len(result.Cameras)}
	result.Summary.ManualItemCount = len(result.ManualQueue)
	for i := range result.Cameras {
		switch result.Cameras[i].Status {
		case StatusCalibrated:
			result.Summary.Calibrated++
		case StatusManualReview:
			result.Summary.ManualReview++
		}
		if len(blockingAmbiguities(result.Cameras[i].Ambiguities)) > 0 {
			result.Summary.Ambiguous++
		}
	}
	sort.SliceStable(result.ManualQueue, func(i, j int) bool {
		if result.ManualQueue[i].CameraID == result.ManualQueue[j].CameraID {
			return result.ManualQueue[i].Reason < result.ManualQueue[j].Reason
		}
		return result.ManualQueue[i].CameraID < result.ManualQueue[j].CameraID
	})
}
