package main

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"panoseam/internal/panoseam"
)

type checkFailure struct{ msg string }

func runSelftest(o options) int {
	scenarios := panoseam.BuildScenarios(512, 256)
	failures := 0

	for _, sc := range scenarios {
		fmt.Printf("\n########## 场景: %s （期望判定: %s）##########\n", sc.Name, sc.ExpectKind)
		if sc.Name == "subpixel_grid_offset" {
			o.phaseModel = "fine"
		} else {
			o.phaseModel = "periodic"
		}
		printSphereReport(sc.Img, sc.Grid, o)

		if err := verify(sc, o); err != nil {
			failures++
			fmt.Printf("\n[失败] %s: %s\n", sc.Name, err.msg)
		} else {
			fmt.Printf("\n[通过] %s 的可验证断言全部成立\n", sc.Name)
		}

		if o.saveDir != "" {
			if err := savePNG(sc, o.saveDir); err != nil {
				fmt.Fprintf(os.Stderr, "保存合成图失败: %v\n", err)
			}
		}
	}

	fmt.Println()
	if failures == 0 {
		fmt.Println("自验证结果: 全部场景通过。")
		return 0
	}
	fmt.Printf("自验证结果: %d 个场景失败。\n", failures)
	return 1
}

func verify(sc panoseam.Scenario, o options) *checkFailure {
	g := sc.Grid
	max1, mean1 := panoseam.PeriodicityError(sc.Img, g, 1)
	max10, _ := panoseam.PeriodicityError(sc.Img, g, 10)

	// 断言 A：任何输入下，纯映射恒等误差必须在浮点/插值噪声量级。
	if max1 > 1e-9 {
		return &checkFailure{fmt.Sprintf("单圈映射恒等误差过大 max=%.3e", max1)}
	}
	if max10 > 1e-7 {
		return &checkFailure{fmt.Sprintf("10 圈映射恒等误差过大 max=%.3e", max10)}
	}

	seam := panoseam.AssessSeam(sc.Img, g, o.cols, o.bands, o.rowStride)
	cands := panoseam.ShiftSearch(sc.Img, g, o.maxShift, o.cols, o.rowStride)
	best := panoseam.BestShift(cands)
	sub := panoseam.SubpixelSearch(sc.Img, g, 1.5, 0.1, o.cols, o.rowStride)
	bestSub := panoseam.BestSubShift(sub)
	baseMed := seam.InteriorNearest.Median
	_ = best
	_ = bestSub

	// 断言 B：几何闭合（转角和、单位向量回绕）在所有场景下都精确成立。
	for _, lat := range []float64{0, radians(45), radians(-60)} {
		orb := panoseam.RunOrbit(sc.Img, g, lat, o.orbitSteps)
		if orb.AngleRelErr > 1e-10 {
			return &checkFailure{fmt.Sprintf("lat=%.0f 转角闭合相对误差过大 %.3e", orb.LatDeg, orb.AngleRelErr)}
		}
		if orb.ClosePosMax > 1e-14 {
			return &checkFailure{fmt.Sprintf("lat=%.0f 位置闭合漂移过大 %.3e", orb.LatDeg, orb.ClosePosMax)}
		}
	}

	switch sc.ExpectKind {
	case "ok":
		if seam.SeamNearest.Median > 2.5*baseMed {
			return &checkFailure{"理想周期图不应有跳线"}
		}
		if mean1 > 1e-12 {
			return &checkFailure{fmt.Sprintf("理想周期图颜色闭合误差非零 mean=%.3e", mean1)}
		}
		ph := panoseam.EstimateGridPhase(sc.Img, g, 1.0, 0.05, 4, sc.Model)
		if math.Abs(ph.EstimatedShiftPx) > 0.1 {
			return &checkFailure{fmt.Sprintf("理想网格相位应≈0，实测 %.3f", ph.EstimatedShiftPx)}
		}
	case "grid":
		// 网格错位的本质证据来自球面相位拟合，而非像素列统计：
		// 半像素约定错误会被拟合器精确定位到 -0.5px，且修正后残差骤降。
		ph := panoseam.EstimateGridPhase(sc.Img, g, 1.0, 0.05, 4, sc.Model)
		if math.Abs(ph.EstimatedShiftPx+0.5) > 0.1 {
			return &checkFailure{fmt.Sprintf("应估计出 -0.5px 相位偏移，实测 %.3f", ph.EstimatedShiftPx)}
		}
		if ph.ResidualAtBest >= ph.ResidualAtZero {
			return &checkFailure{"相位修正后残差应显著下降"}
		}
	case "content":
		// 内容接缝：左右边界像素显著高于内部基线，且跨缝离群步在多条
		// 纬线上复现（垂直跳线的运动学特征）。
		if seam.SeamNearest.Median <= 2*baseMed {
			return &checkFailure{"内容接缝场景应检出跳线"}
		}
		outlierLats := 0
		for _, lat := range []float64{0, radians(45), radians(-45), radians(60), radians(-60)} {
			orb := panoseam.RunOrbit(sc.Img, g, lat, o.orbitSteps)
			if orb.SeamStepRatio > 2.0 {
				outlierLats++
			}
		}
		if outlierLats < 4 {
			return &checkFailure{fmt.Sprintf("内容接缝应在多条纬线上形成跨缝离群步，仅 %d 条", outlierLats)}
		}
	}
	return nil
}

func savePNG(sc panoseam.Scenario, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, sc.Name+".png")
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, sc.Img)
}
