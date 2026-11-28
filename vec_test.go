package volcal

import "testing"

func TestQuaternionMatrixRoundTrip(t *testing.T) {
	r := rodrigues(Vec3{0.3, -0.2, 0.5})
	q := QuatFromMat3(r)
	got := q.Mat3()
	for i := range r {
		if absf(r[i]-got[i]) > 1e-12 {
			t.Fatalf("element %d: got %g want %g\n%v\n%v", i, got[i], r[i], got, r)
		}
	}
	v := Vec3{1, 2, 3}
	if a, b := q.Rotate(v), r.MulVec(v); a.Sub(b).Norm() > 1e-12 {
		t.Fatalf("rotate mismatch: %v %v", a, b)
	}
}

func absf(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
