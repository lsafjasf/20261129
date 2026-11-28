package volcal

import "math"

func poseDelta(base Pose, delta [6]float64) Pose {
	r := rodrigues(Vec3{delta[0], delta[1], delta[2]}).Mul(base.Rotation.Mat3())
	c := base.Center.Add(Vec3{delta[3], delta[4], delta[5]})
	return Pose{Rotation: QuatFromMat3(r), Center: c}
}

func reprojectionResiduals(p Pose, corr []correspondence, k Intrinsics) []Vec2 {
	out := make([]Vec2, len(corr))
	for i := range corr {
		pc := p.cameraPoint(corr[i].world)
		if pc.Z > 1e-12 {
			out[i] = Vec2{k.FX*pc.X/pc.Z + k.CX - corr[i].pixel.X, k.FY*pc.Y/pc.Z + k.CY - corr[i].pixel.Y}
		} else {
			out[i] = Vec2{1e6, 1e6}
		}
	}
	return out
}

func robustWeight(conf, err, threshold float64) float64 {
	if threshold <= 0 {
		threshold = 3
	}
	if err <= threshold {
		return conf
	}
	return conf * threshold / err
}

func weightedCost(p Pose, corr []correspondence, k Intrinsics, threshold float64) float64 {
	r := reprojectionResiduals(p, corr, k)
	cost := 0.0
	for i := range r {
		w := robustWeight(corr[i].confidence, r[i].Norm(), threshold)
		cost += w * r[i].Dot(r[i])
	}
	return cost
}

func pointSpread(corr []correspondence) float64 {
	pts := make([]Vec3, len(corr))
	for i := range corr {
		pts[i] = corr[i].world
	}
	c := meanVec3(pts)
	spread := 0.0
	for _, p := range pts {
		spread = math.Max(spread, p.Sub(c).Norm())
	}
	if spread < 1e-9 {
		return 1
	}
	return spread
}

func refineCandidate(source string, init Pose, corr []correspondence, k Intrinsics, opts Options) (PoseCandidate, bool) {
	if len(corr) < 3 {
		return PoseCandidate{}, false
	}
	spread := pointSpread(corr)
	epsRot := 1e-6
	epsTrans := math.Max(1e-7, spread*1e-6)
	threshold := math.Max(opts.OutlierTolerance, opts.ReprojectionTolerance)
	state := init
	cost := weightedCost(state, corr, k, threshold)
	lambda := 1e-3
	for iter := 0; iter < opts.MaxIterations; iter++ {
		r := reprojectionResiduals(state, corr, k)
		weights := make([]float64, len(r))
		for i := range r {
			weights[i] = robustWeight(corr[i].confidence, r[i].Norm(), threshold)
		}
		jtj, jtr := normalEquations(state, corr, k, weights, epsRot, epsTrans)
		for a := 0; a < 6; a++ {
			jtj[a][a] += lambda * (jtj[a][a] + 1e-12)
		}
		rows := make([][]float64, 6)
		rhs := make([]float64, 6)
		for a := 0; a < 6; a++ {
			rows[a] = jtj[a][:]
			rhs[a] = -jtr[a]
		}
		delta, err := solveSquare(rows, rhs)
		if err != nil {
			lambda *= 10
			if lambda > 1e12 {
				break
			}
			continue
		}
		var d [6]float64
		copy(d[:], delta)
		next := poseDelta(state, d)
		nextCost := weightedCost(next, corr, k, threshold)
		if nextCost < cost {
			state, cost = next, nextCost
			lambda = math.Max(lambda/3, 1e-12)
		} else {
			lambda *= 10
			if lambda > 1e12 {
				break
			}
		}
	}
	cand := evaluateCandidate(source, state, corr, k, opts)
	return cand, true
}

func normalEquations(state Pose, corr []correspondence, k Intrinsics, weights []float64, epsRot, epsTrans float64) (jtj [6][6]float64, jtr [6]float64) {
	r := reprojectionResiduals(state, corr, k)
	for p := 0; p < 6; p++ {
		h := epsRot
		if p >= 3 {
			h = epsTrans
		}
		var plus, minus [6]float64
		plus[p], minus[p] = h, -h
		rp := reprojectionResiduals(poseDelta(state, plus), corr, k)
		rm := reprojectionResiduals(poseDelta(state, minus), corr, k)
		for i := range r {
			jac := Vec2{(rp[i].X - rm[i].X) / (2 * h), (rp[i].Y - rm[i].Y) / (2 * h)}
			w := weights[i]
			jtr[p] += w * (jac.X*r[i].X + jac.Y*r[i].Y)
		}
	}
	for p := 0; p < 6; p++ {
		hp := epsRot
		if p >= 3 {
			hp = epsTrans
		}
		var pp [6]float64
		pp[p] = hp
		rp := reprojectionResiduals(poseDelta(state, pp), corr, k)
		var pm [6]float64
		pm[p] = -hp
		rm := reprojectionResiduals(poseDelta(state, pm), corr, k)
		jp := make([]Vec2, len(corr))
		for i := range jp {
			jp[i] = Vec2{(rp[i].X - rm[i].X) / (2 * hp), (rp[i].Y - rm[i].Y) / (2 * hp)}
		}
		for q := 0; q < 6; q++ {
			hq := epsRot
			if q >= 3 {
				hq = epsTrans
			}
			var qp [6]float64
			qp[q] = hq
			rq := reprojectionResiduals(poseDelta(state, qp), corr, k)
			var qm [6]float64
			qm[q] = -hq
			rqm := reprojectionResiduals(poseDelta(state, qm), corr, k)
			for i := range corr {
				jq := Vec2{(rq[i].X - rqm[i].X) / (2 * hq), (rq[i].Y - rqm[i].Y) / (2 * hq)}
				jtj[p][q] += weights[i] * (jp[i].X*jq.X + jp[i].Y*jq.Y)
			}
		}
	}
	return
}

func evaluateCandidate(source string, p Pose, corr []correspondence, k Intrinsics, opts Options) PoseCandidate {
	threshold := math.Max(opts.OutlierTolerance, opts.ReprojectionTolerance)
	r := reprojectionResiduals(p, corr, k)
	cand := PoseCandidate{Source: source, Pose: p, InlierCount: 0}
	sumSq, maxErr := 0.0, 0.0
	for i := range r {
		e := r[i].Norm()
		sumSq += e * e
		maxErr = math.Max(maxErr, e)
		if e <= threshold {
			cand.InlierCount++
		}
		cand.ChiSquare += corr[i].confidence * e * e / (opts.ReprojectionTolerance * opts.ReprojectionTolerance)
		pc := p.cameraPoint(corr[i].world)
		if pc.Z > 1e-9 {
			cand.PositiveDepth++
		}
	}
	if len(r) > 0 {
		cand.RMSPX = math.Sqrt(sumSq / float64(len(r)))
	}
	cand.MaxPX = maxErr
	minInliers := int(math.Ceil(0.75 * float64(len(corr))))
	if minInliers < 3 {
		minInliers = 3
	}
	cand.Plausible = cand.PositiveDepth == len(corr) &&
		cand.RMSPX <= opts.ReprojectionTolerance &&
		cand.InlierCount >= minInliers
	return cand
}

func duplicateCandidate(c PoseCandidate, existing []PoseCandidate, opts Options) bool {
	angleLimit := math.Min(1e-4, opts.AmbiguityAngleDeg*math.Pi/180/100)
	for _, e := range existing {
		angle := c.Pose.Rotation.AngularDistance(e.Pose.Rotation)
		scale := math.Max(1, math.Max(c.Pose.Center.Norm(), e.Pose.Center.Norm()))
		trans := c.Pose.Center.Sub(e.Pose.Center).Norm() / scale
		if angle < angleLimit && trans < 1e-6 {
			return true
		}
	}
	return false
}
