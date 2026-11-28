package volcal

import (
	"errors"
	"math"
	"sort"
)

type pairView struct {
	marker string
	a      observationWork
	b      observationWork
}

type pairInit struct {
	ia, ib        int
	poseB         Pose
	points        map[string]Vec3
	views         []pairView
	rms           float64
	inliers       int
	parallax      float64
	secondSupport int
}

type reconstruction struct {
	poses   map[int]Pose
	markers map[string]Vec3
	views   map[string][]int
}

func estimateEssential(x1, x2 []Vec3) (Mat3, error) {
	if len(x1) != len(x2) || len(x1) < 8 {
		return Mat3{}, errors.New("essential matrix needs at least eight correspondences")
	}
	rows := make([][]float64, 0, len(x1))
	for i := range x1 {
		a, b := x1[i], x2[i]
		rows = append(rows, []float64{
			b.X * a.X, b.X * a.Y, b.X,
			b.Y * a.X, b.Y * a.Y, b.Y,
			a.X, a.Y, 1,
		})
	}
	e := smallestEigenvector(rows)
	if len(e) != 9 || normN(e) < 1e-15 {
		return Mat3{}, errors.New("degenerate eight-point system")
	}
	var raw Mat3
	copy(raw[:], e)
	u, sigma, v := svd3(raw)
	s := 0.5 * (math.Abs(sigma[0]) + math.Abs(sigma[1]))
	if s < 1e-14 {
		return Mat3{}, errors.New("essential matrix is rank deficient")
	}
	var d Mat3
	d[0], d[4] = s, s
	return u.Mul(d).Mul(v.Transpose()), nil
}

func decomposeEssential(e Mat3) []struct {
	R Mat3
	t Vec3
} {
	u, _, v := svd3(e)
	if u.Det()*v.Det() < 0 {
		v = v.Scale(-1)
	}
	w := Mat3{0, -1, 0, 1, 0, 0, 0, 0, 1}
	wt := w.Transpose()
	r1 := u.Mul(w).Mul(v.Transpose())
	r2 := u.Mul(wt).Mul(v.Transpose())
	t := u.Column(2)
	return []struct {
		R Mat3
		t Vec3
	}{
		{r1, t}, {r1, t.Scale(-1)}, {r2, t}, {r2, t.Scale(-1)},
	}
}

func triangulatePair(x1, x2 Vec3, r Mat3, t Vec3) (Vec3, float64, float64, bool) {
	rows := make([][]float64, 0, 4)
	rows = append(rows,
		[]float64{-1, 0, x1.X, 0},
		[]float64{0, -1, x1.Y, 0},
	)
	u, v := x2.X, x2.Y
	rows = append(rows,
		[]float64{u*r[6] - r[0], u*r[7] - r[1], u*r[8] - r[2], u*t.Z - t.X},
		[]float64{v*r[6] - r[3], v*r[7] - r[4], v*r[8] - r[5], v*t.Z - t.Y},
	)
	h := smallestEigenvector(rows)
	if len(h) != 4 || math.Abs(h[3]) < 1e-12 || !isFinite(h[3]) {
		return Vec3{}, 0, 0, false
	}
	p := Vec3{h[0] / h[3], h[1] / h[3], h[2] / h[3]}
	d1 := p.Z
	d2 := r.MulVec(p).Add(t).Z
	return p, d1, d2, p.IsFinite()
}

func triangulateViews(obs []struct {
	pose Pose
	x    Vec3
}) (Vec3, bool) {
	if len(obs) < 2 {
		return Vec3{}, false
	}
	rows := make([][]float64, 0, 2*len(obs))
	for _, o := range obs {
		rc := o.pose.Rotation.Conjugate().Mat3()
		r0 := Vec3{rc[0], rc[1], rc[2]}
		r1 := Vec3{rc[3], rc[4], rc[5]}
		r2 := Vec3{rc[6], rc[7], rc[8]}
		t0 := -r0.Dot(o.pose.Center)
		t1 := -r1.Dot(o.pose.Center)
		t2 := -r2.Dot(o.pose.Center)
		rows = append(rows,
			[]float64{
				o.x.X*r2.X - r0.X, o.x.X*r2.Y - r0.Y, o.x.X*r2.Z - r0.Z,
				o.x.X*t2 - t0,
			},
			[]float64{
				o.x.Y*r2.X - r1.X, o.x.Y*r2.Y - r1.Y, o.x.Y*r2.Z - r1.Z,
				o.x.Y*t2 - t1,
			},
		)
	}
	h := smallestEigenvector(rows)
	if len(h) != 4 || math.Abs(h[3]) < 1e-12 || !isFinite(h[3]) {
		return Vec3{}, false
	}
	p := Vec3{h[0] / h[3], h[1] / h[3], h[2] / h[3]}
	if !p.IsFinite() {
		return Vec3{}, false
	}
	for _, o := range obs {
		if o.pose.cameraPoint(p).Z <= 1e-9 {
			return Vec3{}, false
		}
	}
	return p, true
}

func sharedPair(a, b *cameraWork) []pairView {
	am := make(map[string]observationWork, len(a.obs))
	for _, o := range a.obs {
		am[o.marker] = o
	}
	var shared []pairView
	for _, o := range b.obs {
		if p, ok := am[o.marker]; ok {
			shared = append(shared, pairView{marker: o.marker, a: p, b: o})
		}
	}
	return shared
}

func initializePair(works []*cameraWork, opts Options) (*pairInit, []string) {
	var best *pairInit
	var warnings []string
	for i := 0; i < len(works); i++ {
		if works[i] == nil {
			continue
		}
		for j := i + 1; j < len(works); j++ {
			if works[j] == nil {
				continue
			}
			shared := sharedPair(works[i], works[j])
			if len(shared) < 8 {
				continue
			}
			x1 := make([]Vec3, len(shared))
			x2 := make([]Vec3, len(shared))
			for k := range shared {
				x1[k], x2[k] = shared[k].a.bearing, shared[k].b.bearing
			}
			e, err := estimateEssential(x1, x2)
			if err != nil {
				continue
			}
			solutions := decomposeEssential(e)
			type scored struct {
				index    int
				poseB    Pose
				points   map[string]Vec3
				rms      float64
				inliers  int
				parallax float64
			}
			var choices []scored
			for si, sol := range solutions {
				if sol.R.Det() < 0 {
					continue
				}
				rc2w := sol.R.Transpose()
				poseB := Pose{Rotation: QuatFromMat3(rc2w), Center: rc2w.MulVec(sol.t).Scale(-1)}
				points := make(map[string]Vec3)
				var depths []float64
				for k := range shared {
					p, d1, d2, ok := triangulatePair(shared[k].a.bearing, shared[k].b.bearing, sol.R, sol.t)
					if !ok || d1 <= 1e-8 || d2 <= 1e-8 {
						continue
					}
					points[shared[k].marker] = p
					depths = append(depths, p.Z)
				}
				if len(points) < 6 {
					continue
				}
				rms, inliers, parallax := scorePairPoints(shared, points, poseB, works[i].k, works[j].k, opts)
				choices = append(choices, scored{si, poseB, points, rms, inliers, parallax})
			}
			if len(choices) == 0 {
				continue
			}
			sort.Slice(choices, func(a, b int) bool {
				if choices[a].inliers != choices[b].inliers {
					return choices[a].inliers > choices[b].inliers
				}
				return choices[a].rms < choices[b].rms
			})
			c := choices[0]
			if c.inliers < 6 || c.rms > opts.ReprojectionTolerance*3 {
				continue
			}
			secondSupport := 0
			if len(choices) > 1 {
				secondSupport = choices[1].inliers
			}
			if c.parallax < math.Asin(clamp(opts.MinBaselineRatio, 0, 0.9)) {
				warnings = append(warnings,
					"initial pair has very low parallax; sign/mirror ambiguity is likely")
			}
			if best == nil || c.inliers > best.inliers || (c.inliers == best.inliers && c.rms < best.rms) {
				best = &pairInit{
					ia: i, ib: j, poseB: c.poseB, points: c.points, views: shared,
					rms: c.rms, inliers: c.inliers, parallax: c.parallax, secondSupport: secondSupport,
				}
			}
		}
	}
	return best, warnings
}

func scorePairPoints(shared []pairView, points map[string]Vec3, poseB Pose, ka, kb Intrinsics, opts Options) (float64, int, float64) {
	poseA := Pose{Rotation: Quat{W: 1}}
	var sq float64
	inliers := 0
	var angles []float64
	for _, v := range shared {
		p, ok := points[v.marker]
		if !ok {
			continue
		}
		e1 := reprojectionError(poseA, p, v.a.pixel, ka)
		e2 := reprojectionError(poseB, p, v.b.pixel, kb)
		e := math.Max(e1, e2)
		sq += e * e
		if e <= math.Max(5, opts.ReprojectionTolerance*2) {
			inliers++
		}
		ray1 := p.Sub(poseA.Center)
		ray2 := p.Sub(poseB.Center)
		if a, ok := ray1.Unit(); ok {
			if b, ok := ray2.Unit(); ok {
				angles = append(angles, math.Acos(clamp(a.Dot(b), -1, 1)))
			}
		}
	}
	rms := 0.0
	if len(points) > 0 {
		rms = math.Sqrt(sq / float64(len(points)))
	}
	parallax := 0.0
	if len(angles) > 0 {
		sort.Float64s(angles)
		parallax = angles[len(angles)/2]
	}
	return rms, inliers, parallax
}

func reprojectionError(pose Pose, world Vec3, pixel Vec2, k Intrinsics) float64 {
	pc := pose.cameraPoint(world)
	if pc.Z <= 1e-12 {
		return 1e9
	}
	pix, ok := k.project(pc)
	if !ok {
		return 1e9
	}
	return pix.Sub(pixel).Norm()
}

func buildReconstruction(init *pairInit, works []*cameraWork, opts Options) *reconstruction {
	r := &reconstruction{
		poses:   map[int]Pose{},
		markers: map[string]Vec3{},
		views:   map[string][]int{},
	}
	r.poses[init.ia] = Pose{Rotation: Quat{W: 1}}
	r.poses[init.ib] = init.poseB
	for _, v := range init.views {
		r.views[v.marker] = []int{init.ia, init.ib}
	}
	for id, p := range init.points {
		r.markers[id] = p
	}
	retriangulate(r, works)
	for pass := 0; pass < len(works)+2; pass++ {
		added := false
		type pending struct {
			index int
			count int
		}
		var queue []pending
		for i, cw := range works {
			if cw == nil {
				continue
			}
			if _, ok := r.poses[i]; ok {
				continue
			}
			queue = append(queue, pending{i, len(correspondencesWithWorld(cw, r.markers))})
		}
		sort.Slice(queue, func(a, b int) bool { return queue[a].count > queue[b].count })
		for _, item := range queue {
			cw := works[item.index]
			corr := correspondencesWithWorld(cw, r.markers)
			required := 4
			world := make([]Vec3, len(corr))
			for j := range corr {
				world[j] = corr[j].world
			}
			if len(world) >= 6 && !isCoplanar(world, opts.PlanarityTolerance) {
				required = 6
			}
			if len(corr) < required {
				continue
			}
			cands, err := solvePnPCandidates(corr, cw.k, opts)
			if err != nil || len(cands) == 0 || !cands[0].Plausible {
				continue
			}
			r.poses[item.index] = cands[0].Pose
			for _, o := range cw.obs {
				r.views[o.marker] = appendUniqueInt(r.views[o.marker], item.index)
			}
			added = true
		}
		if !added {
			break
		}
		retriangulate(r, works)
	}
	for round := 0; round < 2; round++ {
		for i, cw := range works {
			if cw == nil || i == init.ia {
				continue
			}
			if _, ok := r.poses[i]; !ok {
				continue
			}
			corr := correspondencesWithWorld(cw, r.markers)
			if len(corr) < 4 {
				continue
			}
			cands, err := solvePnPCandidates(corr, cw.k, opts)
			if err == nil && len(cands) > 0 && cands[0].Plausible {
				r.poses[i] = cands[0].Pose
			}
		}
		retriangulate(r, works)
	}
	return r
}

func correspondencesWithWorld(cw *cameraWork, world map[string]Vec3) []correspondence {
	out := make([]correspondence, 0, len(cw.obs))
	for _, o := range cw.obs {
		p, ok := world[o.marker]
		if !ok || !o.hasNorm {
			continue
		}
		out = append(out, correspondence{
			marker: o.marker, world: p, pixel: o.pixel, bearing: o.bearing,
			confidence: o.confidence, weight: o.confidence,
		})
	}
	return out
}

func retriangulate(r *reconstruction, works []*cameraWork) {
	byMarker := make(map[string][]int)
	for id, views := range r.views {
		for _, index := range views {
			byMarker[id] = appendUniqueInt(byMarker[id], index)
		}
	}
	for marker, views := range byMarker {
		if len(views) < 2 {
			continue
		}
		var obs []struct {
			pose Pose
			x    Vec3
		}
		for _, index := range views {
			if index < 0 || index >= len(works) || works[index] == nil {
				continue
			}
			pose, ok := r.poses[index]
			if !ok {
				continue
			}
			for _, o := range works[index].obs {
				if o.marker == marker && o.hasNorm {
					obs = append(obs, struct {
						pose Pose
						x    Vec3
					}{pose, o.bearing})
					break
				}
			}
		}
		if p, ok := triangulateViews(obs); ok {
			r.markers[marker] = p
		}
	}
}

func appendUniqueInt(in []int, v int) []int {
	for _, x := range in {
		if x == v {
			return in
		}
	}
	return append(in, v)
}
