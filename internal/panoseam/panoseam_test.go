package panoseam

import (
	"math"
	"testing"
)

func TestGridRoundTrip(t *testing.T) {
	g := NewGrid(640, 320)
	for _, p := range [][2]int{{0, 0}, {123, 77}, {639, 319}, {320, 160}} {
		lon, lat := g.LonLatOf(p[0], p[1])
		x, y := g.XYOf(lon, lat)
		if math.Abs(x-float64(p[0])) > 1e-12 || math.Abs(y-float64(p[1])) > 1e-12 {
			t.Fatalf("round trip mismatch at %v: got (%.4f,%.4f)", p, x, y)
		}
	}
}

func TestGridConventions(t *testing.T) {
	g := NewGrid(360, 180)
	lon0, latTop := g.LonLatOf(0, 0)
	if math.Abs(lon0-tau/720) > 1e-12 {
		t.Fatalf("首列中心经度应为 2π/W 的一半， got %.6f", lon0)
	}
	if math.Abs(latTop-(math.Pi/2-math.Pi/360)) > 1e-12 {
		t.Fatalf("首行中心纬度错误: %.6f", latTop)
	}
	_, latBottom := g.LonLatOf(0, 179)
	if math.Abs(latBottom+latTop) > 1e-12 {
		t.Fatalf("上下边界纬度应关于赤道对称")
	}
}

func TestUnitVectorNormAndBack(t *testing.T) {
	for _, lat := range []float64{-1.2, 0, 0.7, math.Pi / 2 * 0.99} {
		x, y, z := UnitVector(1.234, lat)
		n := math.Sqrt(x*x + y*y + z*z)
		if math.Abs(n-1) > 1e-14 {
			t.Fatalf("单位向量模长 %.12f != 1", n)
		}
		gotLat := math.Asin(z)
		if math.Abs(gotLat-lat) > 1e-12 {
			t.Fatalf("纬度往返错误 %.6f vs %.6f", gotLat, lat)
		}
	}
}

func TestOrbitAngleClosure(t *testing.T) {
	sc := BuildScenarios(256, 128)
	g := sc[0].Grid
	for _, lat := range []float64{0, 0.6, -0.9} {
		orb := RunOrbit(sc[0].Img, g, lat, 1440)
		if orb.AngleRelErr > 1e-10 {
			t.Fatalf("lat=%.2f 转角闭合相对误差过大 %.3e", lat, orb.AngleRelErr)
		}
		want := tau * math.Cos(lat)
		if math.Abs(orb.AngleSum-want) > 1e-5 {
			t.Fatalf("lat=%.2f 转角和 %.6f 应趋近纬线小圆周长角 %.6f", lat, orb.AngleSum, want)
		}
		if orb.ClosePosMax > 1e-13 {
			t.Fatalf("lat=%.2f 位置闭合漂移 %.3e", lat, orb.ClosePosMax)
		}
	}
}

func TestWrapIndex(t *testing.T) {
	cases := map[[2]int]int{
		{0, 8}: 0, {7, 8}: 7, {8, 8}: 0, {-1, 8}: 7, {-9, 8}: 7,
	}
	for in, want := range cases {
		if got := wrapIndex(in[0], in[1]); got != want {
			t.Fatalf("wrapIndex(%d,%d)=%d want %d", in[0], in[1], got, want)
		}
	}
}

func TestPhaseEstimatorDetectsHalfPixel(t *testing.T) {
	sc := BuildScenarios(256, 128)
	grid := sc[1]
	ph := EstimateGridPhase(grid.Img, grid.Grid, 1.0, 0.05, 4, FineModel)
	if math.Abs(ph.EstimatedShiftPx+0.5) > 0.1 {
		t.Fatalf("应识别 -0.5px 相位偏移，got %.3f", ph.EstimatedShiftPx)
	}
	if ph.ResidualAtBest >= ph.ResidualAtZero {
		t.Fatalf("相位修正应降低残差: %.3f vs %.3f", ph.ResidualAtBest, ph.ResidualAtZero)
	}
}
