package volcal

import (
	"fmt"
	"math"
	"sort"
)

func solveRelativeLayout(result *Result, works []*cameraWork, cameraErrors []error, mmap map[string]*MarkerInput, opts Options) {
	init, warnings := initializePair(works, opts)
	result.Warnings = append(result.Warnings, warnings...)
	if init == nil {
		for i, cw := range works {
			cr := &result.Cameras[i]
			if cameraErrors[i] != nil {
				manualCamera(cr, result, "camera_input_invalid", cameraErrors[i].Error(), "correct intrinsics and retry")
				continue
			}
			cr.Intrinsics = &cw.k
			manualCamera(cr, result, "insufficient_overlap",
				"no camera pair shares at least eight markers suitable for a stable essential-matrix initialization",
				"record more common markers or add 3D marker positions")
		}
		return
	}
	result.Warnings = append(result.Warnings,
		fmt.Sprintf("initialized reconstruction from cameras %s and %s (rms %.3f px, %d inliers, parallax %.3f deg)",
			works[init.ia].input.ID, works[init.ib].input.ID, init.rms, init.inliers, init.parallax*180/math.Pi))
	rec := buildReconstruction(init, works, opts)
	for i, cw := range works {
		cr := &result.Cameras[i]
		if cameraErrors[i] != nil {
			manualCamera(cr, result, "camera_input_invalid", cameraErrors[i].Error(), "correct intrinsics and retry")
			continue
		}
		cr.Intrinsics = &cw.k
		pose, registered := rec.poses[i]
		corr := correspondencesWithWorld(cw, rec.markers)
		var cands []PoseCandidate
		if len(corr) >= 3 {
			cands, _ = solvePnPCandidates(corr, cw.k, opts)
		}
		if len(cands) > 0 {
			cr.Candidates = append([]PoseCandidate(nil), cands...)
			cr.RMSPX = cands[0].RMSPX
			if cands[0].Plausible {
				pose = cands[0].Pose
				registered = true
			}
		}
		if !registered {
			manualCamera(cr, result, "not_registered",
				fmt.Sprintf("incremental reconstruction could not establish a pose from %d reconstructed marker observations", len(corr)),
				"add overlap with the connected component or review missing/inlier marker detections")
			cr.Ambiguities = detectAmbiguities(cw, corr, cands, mmap, opts)
			continue
		}
		p := pose
		cr.Pose = &p
		cr.Ambiguities = detectAmbiguities(cw, corr, cands, mmap, opts)
		if i == init.ia || i == init.ib {
			if init.parallax < math.Asin(clamp(opts.MinBaselineRatio, 0, 0.9)) {
				cr.Ambiguities = append(cr.Ambiguities, Ambiguity{
					Kind:     "sign",
					Message:  "the initialization pair has near-zero parallax; translation sign and depth are ill-conditioned",
					Blocking: true,
				})
			}
			if init.secondSupport > 0 && init.secondSupport >= int(math.Ceil(0.8*float64(init.inliers))) {
				cr.Ambiguities = append(cr.Ambiguities, Ambiguity{
					Kind:     "sign",
					Message:  "two essential-matrix decompositions have comparable cheirality support",
					Blocking: true,
				})
			}
		}
		if len(blockingAmbiguities(cr.Ambiguities)) > 0 {
			cr.Status = StatusManualReview
			result.ManualQueue = append(result.ManualQueue, manualItem(
				cr.ID, "pose_ambiguous", ambiguityDetail(blockingAmbiguities(cr.Ambiguities)),
				"choose a candidate or add a non-planar, uniquely identified marker view",
				candidateIDs(cands)))
		} else {
			cr.Status = StatusCalibrated
		}
		cr.UsedMarkers = correspondenceMarkers(corr)
	}

	ids := make([]string, 0, len(rec.markers))
	for id := range rec.markers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		result.ReconstructedMarkers = append(result.ReconstructedMarkers, ReconstructedMarker{
			ID:       id,
			Position: rec.markers[id],
			Views:    len(rec.views[id]),
		})
	}
}
