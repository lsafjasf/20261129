package volcal

import (
	"errors"
	"math"
)

type norm2D struct {
	center Vec2
	scale  float64
}

func normalizePoints2D(points []Vec2) ([]Vec2, norm2D) {
	var c Vec2
	for _, p := range points {
		c = c.Add(p)
	}
	if len(points) > 0 {
		c = c.Scale(1 / float64(len(points)))
	}
	meanDist := 0.0
	for _, p := range points {
		meanDist += p.Sub(c).Norm()
	}
	if len(points) > 0 {
		meanDist /= float64(len(points))
	}
	scale := 1.0
	if meanDist > 1e-14 {
		scale = math.Sqrt2 / meanDist
	}
	out := make([]Vec2, len(points))
	for i, p := range points {
		out[i] = p.Sub(c).Scale(scale)
	}
	return out, norm2D{center: c, scale: scale}
}

func (n norm2D) matrix() Mat3 {
	return Mat3{n.scale, 0, -n.scale * n.center.X, 0, n.scale, -n.scale * n.center.Y, 0, 0, 1}
}

func (n norm2D) inverseMatrix() Mat3 {
	inv := 1 / n.scale
	return Mat3{inv, 0, n.center.X, 0, inv, n.center.Y, 0, 0, 1}
}

// estimateHomography maps source 2D points to destination 2D points using a
// normalized direct linear transform.
func estimateHomography(src, dst []Vec2) (Mat3, error) {
	if len(src) != len(dst) || len(src) < 4 {
		return Mat3{}, errors.New("homography requires at least four point pairs")
	}
	sn, snorm := normalizePoints2D(src)
	dn, dnorm := normalizePoints2D(dst)
	rows := make([][]float64, 0, 2*len(src))
	for i := range sn {
		x, y := sn[i].X, sn[i].Y
		u, v := dn[i].X, dn[i].Y
		rows = append(rows,
			[]float64{-x, -y, -1, 0, 0, 0, u * x, u * y, u},
			[]float64{0, 0, 0, -x, -y, -1, v * x, v * y, v},
		)
	}
	h := smallestEigenvector(rows)
	if len(h) != 9 || normN(h) < 1e-14 {
		return Mat3{}, errors.New("degenerate homography system")
	}
	var hn Mat3
	copy(hn[:], h)
	denorm := dnorm.inverseMatrix().Mul(hn).Mul(snorm.matrix())
	if math.Abs(denorm.Det()) < 1e-15 {
		return Mat3{}, errors.New("degenerate homography")
	}
	denorm = denorm.Scale(1 / denorm.Frobenius())
	return denorm, nil
}

func (m Mat3) Scale(s float64) Mat3 {
	var out Mat3
	for i, v := range m {
		out[i] = v * s
	}
	return out
}

func applyHomography(h Mat3, p Vec2) (Vec2, bool) {
	x := h[0]*p.X + h[1]*p.Y + h[2]
	y := h[3]*p.X + h[4]*p.Y + h[5]
	w := h[6]*p.X + h[7]*p.Y + h[8]
	if math.Abs(w) < 1e-15 || !isFinite(x) || !isFinite(y) || !isFinite(w) {
		return Vec2{}, false
	}
	return Vec2{x / w, y / w}, true
}
