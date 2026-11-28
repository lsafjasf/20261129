package volcal

import (
	"errors"
	"math"
	"sort"
)

type correspondence struct {
	marker     string
	world      Vec3
	pixel      Vec2
	bearing    Vec3
	confidence float64
	weight     float64
}

type rawCandidate struct {
	source string
	pose   Pose
}

func buildCorrespondences(cw *cameraWork, mmap map[string]*MarkerInput) []correspondence {
	out := make([]correspondence, 0, len(cw.obs))
	for _, o := range cw.obs {
		m := mmap[o.marker]
		if m == nil || m.Position == nil || !o.hasNorm {
			continue
		}
		out = append(out, correspondence{
			marker:     o.marker,
			world:      *m.Position,
			pixel:      o.pixel,
			bearing:    o.bearing,
			confidence: o.confidence,
			weight:     o.confidence,
		})
	}
	return out
}

func solvePnPCandidates(corr []correspondence, k Intrinsics, opts Options) ([]PoseCandidate, error) {
	if len(corr) < 3 {
		return nil, errors.New("fewer than three 3D-2D correspondences")
	}
	world := make([]Vec3, len(corr))
	for i := range corr {
		world[i] = corr[i].world
	}
	planar := isCoplanar(world, opts.PlanarityTolerance)
	var raw []rawCandidate
	var err error
	if planar {
		raw, err = planarPoseCandidates(corr)
	} else {
		raw, err = dltPoseCandidates(corr)
	}
	if err != nil {
		return nil, err
	}
	seen := make([]PoseCandidate, 0, len(raw))
	for _, rc := range raw {
		if !rc.pose.valid() {
			continue
		}
		cand, ok := refineCandidate(rc.source, rc.pose, corr, k, opts)
		if !ok || !cand.Pose.valid() {
			continue
		}
		if duplicateCandidate(cand, seen, opts) {
			continue
		}
		seen = append(seen, cand)
	}
	for _, rc := range raw {
		if !rc.pose.valid() {
			continue
		}
		ev := evaluateCandidate(rc.source+"_raw", rc.pose, corr, k, opts)
		if !ev.Plausible || duplicateCandidate(ev, seen, opts) {
			continue
		}
		seen = append(seen, ev)
	}
	if len(seen) == 0 {
		return nil, errors.New("no finite pose candidate")
	}
	sort.SliceStable(seen, func(i, j int) bool {
		if seen[i].Plausible != seen[j].Plausible {
			return seen[i].Plausible
		}
		return seen[i].RMSPX < seen[j].RMSPX
	})
	for i := range seen {
		seen[i].ID = "candidate-" + string(rune('a'+i))
	}
	return seen, nil
}

func planarPoseCandidates(corr []correspondence) ([]rawCandidate, error) {
	world := make([]Vec3, len(corr))
	dst := make([]Vec2, len(corr))
	for i := range corr {
		world[i] = corr[i].world
		dst[i] = Vec2{corr[i].bearing.X, corr[i].bearing.Y}
	}
	origin, axis1, axis2, normal, src := inferPlaneMappingFromPoints(world)
	h, err := estimateHomography(src, dst)
	if err != nil {
		return nil, err
	}
	if math.Abs(h[8]) < 1e-15 {
		return nil, errors.New("homography has zero homogeneous scale")
	}
	h = h.Scale(1 / h[8])
	rots := planarRotations(h)
	var out []rawCandidate
	for i, rp := range rots {
		tp := solveTranslation(rp, src, dst)
		if !tp.IsFinite() {
			continue
		}
		pose := planePoseToWorld(rp, tp, origin, axis1, axis2, normal)
		srcName := "ippe_a"
		if i == 1 {
			srcName = "ippe_b"
		}
		out = append(out, rawCandidate{source: srcName, pose: pose})
	}
	out = append(out, homographySignCandidates(h, origin, axis1, axis2, normal)...)
	return out, nil
}

func inferPlaneMappingFromPoints(points []Vec3) (origin, axis1, axis2, normal Vec3, pts2 []Vec2) {
	origin = meanVec3(points)
	axis1, axis2, normal, _ = planeFrame(points)
	for _, p := range points {
		d := p.Sub(origin)
		pts2 = append(pts2, Vec2{d.Dot(axis1), d.Dot(axis2)})
	}
	return
}

func planePoseToWorld(rp Mat3, tp, origin, axis1, axis2, normal Vec3) Pose {
	var m Mat3
	m.SetColumn(0, axis1)
	m.SetColumn(1, axis2)
	m.SetColumn(2, normal)
	rwc := m.Mul(rp.Transpose())
	center := origin.Sub(rwc.MulVec(tp))
	return Pose{Rotation: QuatFromMat3(rwc), Center: center}
}

func solveTranslation(r Mat3, object, image []Vec2) Vec3 {
	var ata [3][3]float64
	var atb [3]float64
	for i := range object {
		q := Vec3{object[i].X, object[i].Y, 0}
		rq := r.MulVec(q)
		b := Vec3{image[i].X, image[i].Y, 1}
		rows := [2][3]float64{
			{-b.Z, 0, b.Y},
			{0, -b.Z, b.X},
		}
		rhs := [2]float64{
			-b.Y*rq.Z + b.Z*rq.Y,
			-b.X*rq.Z + b.Z*rq.X,
		}
		for k := 0; k < 2; k++ {
			for a := 0; a < 3; a++ {
				atb[a] += rows[k][a] * rhs[k]
				for c := 0; c < 3; c++ {
					ata[a][c] += rows[k][a] * rows[k][c]
				}
			}
		}
	}
	x, err := solveSquare([][]float64{
		{ata[0][0], ata[0][1], ata[0][2]},
		{ata[1][0], ata[1][1], ata[1][2]},
		{ata[2][0], ata[2][1], ata[2][2]},
	}, atb[:])
	if err != nil {
		return Vec3{}
	}
	return Vec3{x[0], x[1], x[2]}
}

func planarRotations(h Mat3) [2]Mat3 {
	j00 := h[0] - h[6]*h[2]
	j01 := h[1] - h[7]*h[2]
	j10 := h[3] - h[6]*h[5]
	j11 := h[4] - h[7]*h[5]
	rv := rotateVecToZ(Vec3{h[2], h[5], 1}).Transpose()
	b00 := rv[0] - h[2]*rv[6]
	b01 := rv[1] - h[2]*rv[7]
	b10 := rv[3] - h[5]*rv[6]
	b11 := rv[4] - h[5]*rv[7]
	det := b00*b11 - b01*b10
	if math.Abs(det) < 1e-15 {
		return [2]Mat3{Identity3(), Identity3()}
	}
	binv00, binv01 := b11/det, -b01/det
	binv10, binv11 := -b10/det, b00/det
	a00 := binv00*j00 + binv01*j10
	a01 := binv00*j01 + binv01*j11
	a10 := binv10*j00 + binv11*j10
	a11 := binv10*j01 + binv11*j11
	ata00 := a00*a00 + a01*a01
	ata01 := a00*a10 + a01*a11
	ata11 := a10*a10 + a11*a11
	gamma2 := 0.5 * (ata00 + ata11 + math.Sqrt((ata00-ata11)*(ata00-ata11)+4*ata01*ata01))
	if gamma2 < 0 || !isFinite(gamma2) {
		return [2]Mat3{Identity3(), Identity3()}
	}
	gamma := math.Sqrt(gamma2)
	if gamma < 1e-14 {
		return [2]Mat3{Identity3(), Identity3()}
	}
	rt00, rt01 := a00/gamma, a01/gamma
	rt10, rt11 := a10/gamma, a11/gamma
	b0 := math.Sqrt(math.Max(0, 1-rt00*rt00-rt10*rt10))
	b1 := math.Sqrt(math.Max(0, 1-rt01*rt01-rt11*rt11))
	if -rt00*rt01-rt10*rt11 < 0 {
		b1 = -b1
	}
	var r1, r2 Mat3
	for row := 0; row < 3; row++ {
		x := rv[3*row]
		y := rv[3*row+1]
		z := rv[3*row+2]
		n0 := rt00*x + rt10*y + b0*z
		n1 := rt01*x + rt11*y + b1*z
		n2 := (b1*rt10-b0*rt11)*x + (b0*rt01-b1*rt00)*y + (rt00*rt11-rt01*rt10)*z
		r1.Set(row, 0, n0)
		r1.Set(row, 1, n1)
		r1.Set(row, 2, n2)
		r2.Set(row, 0, rt00*x+rt10*y-b0*z)
		r2.Set(row, 1, rt01*x+rt11*y-b1*z)
		r2.Set(row, 2, (b0*rt11-b1*rt10)*x+(b1*rt00-b0*rt01)*y+(rt00*rt11-rt01*rt10)*z)
	}
	return [2]Mat3{nearestRotation(r1), nearestRotation(r2)}
}

func rotateVecToZ(a Vec3) Mat3 {
	n := a.Norm()
	if n < 1e-15 {
		return Identity3()
	}
	ax, ay, az := a.X/n, a.Y/n, a.Z/n
	c := az
	if math.Abs(1+c) < 1e-12 {
		return Mat3{1, 0, 0, 0, 1, 0, 0, 0, -1}
	}
	d := 1 / (1 + c)
	ax2, ay2, axay := ax*ax, ay*ay, ax*ay
	return Mat3{
		-ax2*d + 1, -axay * d, -ax,
		-axay * d, -ay2*d + 1, -ay,
		ax, ay, 1 - (ax2+ay2)*d,
	}
}

func homographySignCandidates(h Mat3, origin, axis1, axis2, normal Vec3) []rawCandidate {
	h1 := h.Column(0)
	h2 := h.Column(1)
	h3 := h.Column(2)
	s := 0.5 * (h1.Norm() + h2.Norm())
	if s < 1e-14 {
		return nil
	}
	var out []rawCandidate
	for _, sign := range []float64{1, -1} {
		r1 := h1.Scale(sign / s)
		r2 := h2.Scale(sign / s)
		r3 := r1.Cross(r2)
		var m Mat3
		m.SetColumn(0, r1)
		m.SetColumn(1, r2)
		m.SetColumn(2, r3)
		rp := nearestRotation(m)
		tp := h3.Scale(sign / s)
		out = append(out, rawCandidate{
			source: "homography_sign",
			pose:   planePoseToWorld(rp, tp, origin, axis1, axis2, normal),
		})
	}
	return out
}

func normalizePoints3D(points []Vec3) ([]Vec3, Vec3, float64) {
	c := meanVec3(points)
	meanDist := 0.0
	for _, p := range points {
		meanDist += p.Sub(c).Norm()
	}
	if len(points) > 0 {
		meanDist /= float64(len(points))
	}
	s := 1.0
	if meanDist > 1e-14 {
		s = math.Sqrt(3) / meanDist
	}
	out := make([]Vec3, len(points))
	for i, p := range points {
		out[i] = p.Sub(c).Scale(s)
	}
	return out, c, s
}

func dltPoseCandidates(corr []correspondence) ([]rawCandidate, error) {
	if len(corr) < 6 {
		return nil, errors.New("non-coplanar PnP requires at least six correspondences")
	}
	world := make([]Vec3, len(corr))
	for i := range corr {
		world[i] = corr[i].world
	}
	normWorld, center, scale := normalizePoints3D(world)
	rows := make([][]float64, 0, 2*len(corr))
	for i := range corr {
		p := normWorld[i]
		x, y := corr[i].bearing.X, corr[i].bearing.Y
		rows = append(rows,
			[]float64{p.X, p.Y, p.Z, 1, 0, 0, 0, 0, -x * p.X, -x * p.Y, -x * p.Z, -x},
			[]float64{0, 0, 0, 0, p.X, p.Y, p.Z, 1, -y * p.X, -y * p.Y, -y * p.Z, -y},
		)
	}
	pv := smallestEigenvector(rows)
	if len(pv) != 12 || normN(pv) < 1e-14 {
		return nil, errors.New("degenerate PnP-DLT system")
	}
	var m Mat3
	m[0], m[1], m[2] = pv[0], pv[1], pv[2]
	m[3], m[4], m[5] = pv[4], pv[5], pv[6]
	m[6], m[7], m[8] = pv[8], pv[9], pv[10]
	t := Vec3{pv[3], pv[7], pv[11]}
	alpha := (m.Column(0).Norm() + m.Column(1).Norm() + m.Column(2).Norm()) / 3
	if alpha < 1e-14 {
		return nil, errors.New("PnP-DLT produced a singular rotation")
	}
	var out []rawCandidate
	for _, sign := range []float64{1, -1} {
		a := alpha * sign
		rn := nearestRotation(m.Scale(1 / a))
		tn := t.Scale(1 / a)
		rwc := rn.Transpose()
		centerW := center.Sub(rwc.MulVec(tn).Scale(scale))
		out = append(out, rawCandidate{
			source: "pnp_dlt",
			pose:   Pose{Rotation: QuatFromMat3(rwc), Center: centerW},
		})
	}
	return out, nil
}
