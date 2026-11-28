package volcal

import (
	"errors"
	"math"
	"sort"
)

func dotN(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func normN(a []float64) float64 { return math.Sqrt(dotN(a, a)) }

// solveSquare solves A x = b with partial-pivoted Gaussian elimination.
func solveSquare(a [][]float64, b []float64) ([]float64, error) {
	n := len(b)
	if len(a) != n {
		return nil, errors.New("matrix dimension mismatch")
	}
	m := make([][]float64, n)
	for i := range a {
		m[i] = append(append([]float64(nil), a[i]...), b[i])
	}
	for col := 0; col < n; col++ {
		pivot := col
		for row := col + 1; row < n; row++ {
			if math.Abs(m[row][col]) > math.Abs(m[pivot][col]) {
				pivot = row
			}
		}
		if math.Abs(m[pivot][col]) < 1e-14 {
			return nil, errors.New("singular matrix")
		}
		m[col], m[pivot] = m[pivot], m[col]
		p := m[col][col]
		for j := col; j <= n; j++ {
			m[col][j] /= p
		}
		for row := 0; row < n; row++ {
			if row == col {
				continue
			}
			f := m[row][col]
			if f == 0 {
				continue
			}
			for j := col; j <= n; j++ {
				m[row][j] -= f * m[col][j]
			}
		}
	}
	x := make([]float64, n)
	for i := range x {
		x[i] = m[i][n]
	}
	return x, nil
}

// symmetricEigen returns eigenpairs sorted by descending eigenvalue.
// Eigenvectors are columns of the returned matrix.
func symmetricEigen(in [][]float64) ([]float64, [][]float64) {
	n := len(in)
	a := make([][]float64, n)
	v := make([][]float64, n)
	for i := 0; i < n; i++ {
		a[i] = append([]float64(nil), in[i]...)
		v[i] = make([]float64, n)
		v[i][i] = 1
	}
	maxSweeps := 100 * n * n
	for sweep := 0; sweep < maxSweeps; sweep++ {
		p, q, mx := 0, 1, 0.0
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if math.Abs(a[i][j]) > mx {
					mx, p, q = math.Abs(a[i][j]), i, j
				}
			}
		}
		if mx < 1e-15 {
			break
		}
		theta := 0.5 * math.Atan2(2*a[p][q], a[q][q]-a[p][p])
		c, s := math.Cos(theta), math.Sin(theta)
		for k := 0; k < n; k++ {
			apk, aqk := a[p][k], a[q][k]
			a[p][k] = c*apk - s*aqk
			a[q][k] = s*apk + c*aqk
		}
		for k := 0; k < n; k++ {
			akp, akq := a[k][p], a[k][q]
			a[k][p] = c*akp - s*akq
			a[k][q] = s*akp + c*akq
		}
		for k := 0; k < n; k++ {
			vkp, vkq := v[k][p], v[k][q]
			v[k][p] = c*vkp - s*vkq
			v[k][q] = s*vkp + c*vkq
		}
		a[p][q], a[q][p] = 0, 0
	}
	type pair struct {
		val float64
		vec []float64
	}
	pairs := make([]pair, n)
	for i := 0; i < n; i++ {
		pairs[i] = pair{a[i][i], append([]float64(nil), columnOf(v, i)...)}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].val > pairs[j].val })
	vals := make([]float64, n)
	vecs := make([][]float64, n)
	for i := range pairs {
		vals[i] = pairs[i].val
		vecs[i] = pairs[i].vec
	}
	return vals, vecs
}

func columnOf(a [][]float64, c int) []float64 {
	out := make([]float64, len(a))
	for r := range a {
		out[r] = a[r][c]
	}
	return out
}

// smallestEigenvector solves the homogeneous least-squares problem min ||A x||.
func smallestEigenvector(rows [][]float64) []float64 {
	if len(rows) == 0 {
		return nil
	}
	n := len(rows[0])
	ata := make([][]float64, n)
	for i := range ata {
		ata[i] = make([]float64, n)
	}
	for _, row := range rows {
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				ata[i][j] += row[i] * row[j]
			}
		}
	}
	_, vecs := symmetricEigen(ata)
	return vecs[n-1]
}

// svd3 computes A = U diag(s) V^T for a 3x3 matrix.
func svd3(a Mat3) (Mat3, [3]float64, Mat3) {
	ata := a.Transpose().Mul(a)
	rows := make([][]float64, 3)
	for i := range rows {
		rows[i] = []float64{ata[3*i], ata[3*i+1], ata[3*i+2]}
	}
	vals, vecs := symmetricEigen(rows)
	var s [3]float64
	var v Mat3
	for i := 0; i < 3; i++ {
		if vals[i] < 0 && vals[i] > -1e-12 {
			vals[i] = 0
		}
		s[i] = math.Sqrt(math.Max(vals[i], 0))
		for r := 0; r < 3; r++ {
			v.Set(r, i, vecs[i][r])
		}
	}
	var u Mat3
	for i := 0; i < 3; i++ {
		c := a.MulVec(v.Column(i))
		if s[i] > 1e-14 {
			c = c.Scale(1 / s[i])
		}
		u.SetColumn(i, c)
	}
	u0, ok0 := u.Column(0).Unit()
	if !ok0 {
		u = Identity3()
	} else {
		u.SetColumn(0, u0)
		u1 := u.Column(1).Sub(u0.Scale(u0.Dot(u.Column(1))))
		if u1, ok0 = u1.Unit(); !ok0 {
			u = Identity3()
		} else {
			u.SetColumn(1, u1)
			u.SetColumn(2, u0.Cross(u1))
		}
	}
	if a.Det() < 0 {
		for r := 0; r < 3; r++ {
			u.Set(r, 2, -u.At(r, 2))
		}
		s[2] = -s[2]
	}
	return u, s, v
}

func nearestRotation(m Mat3) Mat3 {
	u, _, v := svd3(m)
	r := u.Mul(v.Transpose())
	if r.Det() < 0 {
		var d Mat3 = Identity3()
		d[8] = -1
		r = u.Mul(d).Mul(v.Transpose())
	}
	return r
}

func rodrigues(w Vec3) Mat3 {
	theta := w.Norm()
	if theta < 1e-14 {
		return Identity3()
	}
	k := w.Scale(1 / theta)
	c, s := math.Cos(theta), math.Sin(theta)
	t := 1 - c
	return Mat3{
		t*k.X*k.X + c, t*k.X*k.Y - s*k.Z, t*k.X*k.Z + s*k.Y,
		t*k.X*k.Y + s*k.Z, t*k.Y*k.Y + c, t*k.Y*k.Z - s*k.X,
		t*k.X*k.Z - s*k.Y, t*k.Y*k.Z + s*k.X, t*k.Z*k.Z + c,
	}
}

func meanVec3(points []Vec3) Vec3 {
	var c Vec3
	for _, p := range points {
		c = c.Add(p)
	}
	if len(points) > 0 {
		c = c.Scale(1 / float64(len(points)))
	}
	return c
}

func covariance3(points []Vec3, center Vec3) Mat3 {
	var c Mat3
	for _, p := range points {
		d := p.Sub(center)
		c[0] += d.X * d.X
		c[1] += d.X * d.Y
		c[2] += d.X * d.Z
		c[4] += d.Y * d.Y
		c[5] += d.Y * d.Z
		c[8] += d.Z * d.Z
	}
	c[3], c[6], c[7] = c[1], c[2], c[5]
	if len(points) > 0 {
		for i := range c {
			c[i] /= float64(len(points))
		}
	}
	return c
}

// planeFrame returns an orthonormal basis (axis1, axis2, normal) and RMS
// out-of-plane distance for the supplied points.
func planeFrame(points []Vec3) (Vec3, Vec3, Vec3, float64) {
	c := meanVec3(points)
	cov := covariance3(points, c)
	rows := make([][]float64, 3)
	for i := range rows {
		rows[i] = []float64{cov[3*i], cov[3*i+1], cov[3*i+2]}
	}
	vals, vecs := symmetricEigen(rows)
	axis1 := Vec3{vecs[0][0], vecs[0][1], vecs[0][2]}.Scale(math.Sqrt(math.Max(vals[0], 0)))
	axis2 := Vec3{vecs[1][0], vecs[1][1], vecs[1][2]}.Scale(math.Sqrt(math.Max(vals[1], 0)))
	normal := Vec3{vecs[2][0], vecs[2][1], vecs[2][2]}
	if a, ok := axis1.Unit(); ok {
		axis1 = a
	}
	if a, ok := axis2.Unit(); ok {
		axis2 = a
	}
	axis2 = normal.Cross(axis1)
	if a, ok := axis2.Unit(); ok {
		axis2 = a
	}
	normal = axis1.Cross(axis2)
	rms := 0.0
	for _, p := range points {
		d := p.Sub(c).Dot(normal)
		rms += d * d
	}
	if len(points) > 0 {
		rms = math.Sqrt(rms / float64(len(points)))
	}
	return axis1, axis2, normal, rms
}

func isCoplanar(points []Vec3, tolerance float64) bool {
	if len(points) < 4 {
		return true
	}
	c := meanVec3(points)
	extent := 0.0
	for _, p := range points {
		extent = math.Max(extent, p.Sub(c).Norm())
	}
	if extent < 1e-14 {
		return true
	}
	_, _, _, rms := planeFrame(points)
	return rms/extent <= tolerance
}

func clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}
