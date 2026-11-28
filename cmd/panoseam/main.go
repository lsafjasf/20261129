package main

import (
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"panoseam/internal/panoseam"
)

type options struct {
	selftest   bool
	saveDir    string
	bands      int
	cols       int
	maxShift   int
	rowStride  int
	orbitSteps int
	phaseModel string
}

func main() {
	var o options
	flag.BoolVar(&o.selftest, "selftest", false, "使用内置合成全景自验证（无需输入图像）")
	flag.StringVar(&o.saveDir, "save", "", "自验证合成图输出目录（PNG）")
	flag.IntVar(&o.bands, "bands", 6, "接缝统计的纬度带数量")
	flag.IntVar(&o.cols, "cols", 4, "边界两侧参与比较的列对数 K")
	flag.IntVar(&o.maxShift, "max-shift", 0, "整数循环移位搜索范围（列）；0 表示扫描整圈 W/2")
	flag.IntVar(&o.rowStride, "row-stride", 2, "行抽样步长")
	flag.IntVar(&o.orbitSteps, "orbit-steps", 720, "沿纬线轨道的采样步数")
	flag.StringVar(&o.phaseModel, "phase-model", "", "相位拟合参照模型名（selftest 内置：periodic|fine）")
	flag.Parse()

	if o.selftest {
		os.Exit(runSelftest(o))
	}
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "用法: panoseam [选项] <全景图.png|.jpg>，或使用 -selftest")
		flag.PrintDefaults()
		os.Exit(2)
	}
	os.Exit(runFile(flag.Arg(0), o))
}

func loadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

func runFile(path string, o options) int {
	img, err := loadImage(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取图像失败: %v\n", err)
		return 1
	}
	b := img.Bounds()
	g := panoseam.NewGrid(b.Dx(), b.Dy())

	fmt.Printf("图像: %s  尺寸: %dx%d\n", filepath.Base(path), g.W, g.H)
	printSphereReport(img, g, o)
	return 0
}

func printSphereReport(img image.Image, g panoseam.Grid, o options) {
	maxShift := o.maxShift
	if maxShift <= 0 {
		maxShift = g.W / 2 // 默认整圈扫描，覆盖任意经度的内容阶跃
	}
	// 1. 纯映射层：经度 2π 周期性（含多整圈漂移）。
	max1, mean1 := panoseam.PeriodicityError(img, g, 1)
	max10, mean10 := panoseam.PeriodicityError(img, g, 10)
	fmt.Println("\n== 球面经纬映射 ==")
	fmt.Printf("网格约定: lon=2π(c+0.5)/W, lat=π/2-π(r+0.5)/H；经度方向 2π 回绕\n")
	fmt.Printf("恒等误差 I(lon+2π) ≡ I(lon): 均值 %.3e 最大值 %.3e（0..255 欧氏距离）\n", mean1, max1)
	fmt.Printf("绕 10 整圈后 I(lon+20π)     : 均值 %.3e 最大值 %.3e\n", mean10, max10)

	// 2. 左右边界列像素 vs 内部相邻列基线。
	seam := panoseam.AssessSeam(img, g, o.cols, o.bands, o.rowStride)
	fmt.Println("\n== 左右边界像素对比（K 对列，按纬度带）==")
	fmt.Printf("内部相邻列基线(列距1): 均值 %.3f 中位 %.3f P95 %.3f 最大 %.3f\n",
		seam.InteriorNearest.Mean, seam.InteriorNearest.Median,
		seam.InteriorNearest.P95, seam.InteriorNearest.Max)
	fmt.Printf("跨缝最近一对(列距1) : 均值 %.3f 中位 %.3f P95 %.3f 最大 %.3f  中位/基线=%.2fx\n",
		seam.SeamNearest.Mean, seam.SeamNearest.Median, seam.SeamNearest.P95,
		seam.SeamNearest.Max, seam.SeamToBaseMed)
	fmt.Printf("跨缝 K 对列合计     : 均值 %.3f 中位 %.3f P95 %.3f 最大 %.3f  P95/基线=%.2fx\n",
		seam.SeamOverall.Mean, seam.SeamOverall.Median, seam.SeamOverall.P95,
		seam.SeamOverall.Max, seam.SeamToBaseP95)
	for i, st := range seam.SeamByBand {
		lat0 := 90 - 180*float64(i)/float64(o.bands)
		lat1 := 90 - 180*float64(i+1)/float64(o.bands)
		fmt.Printf("  纬度带 %6.1f°..%6.1f°: 均值 %7.3f P95 %7.3f 最大 %7.3f\n",
			lat0, lat1, st.Mean, st.P95, st.Max)
	}

	// 3. 整数与亚像素循环移位搜索。
	cands := panoseam.ShiftSearch(img, g, maxShift, o.cols, o.rowStride)
	panoseam.NormalizeScores(cands, seam.InteriorNearest.Median)
	panoseam.FillHighFrac(cands, img, g, maxShift, o.rowStride, seam.InteriorNearest.P95)
	best := panoseam.BestShift(cands)
	sub := panoseam.SubpixelSearch(img, g, 1.5, 0.1, o.cols, o.rowStride)
	panoseam.NormalizeSubScores(sub, seam.InteriorNearest.Median)
	bestSub := panoseam.BestSubShift(sub)
	fmt.Println("\n== 循环移位诊断（平移是否可修复跳线）==")
	baseMed := seam.InteriorNearest.Median
	fmt.Printf("当前切分点(shift=0): 均值 %.3f P95 %.3f（内部梯度中位 %.3f）\n",
		cands[maxShift].Mean, cands[maxShift].P95, baseMed)
	fmt.Printf("最优整数切分点     : shift=%+d 列, 均值 %.3f 归一化评分 %.2f\n",
		best.Shift, best.Mean, best.Score)
	fmt.Printf("最优亚像素重采样   : delta=%+.2f px, 均值 %.3f 归一化评分 %.2f\n",
		bestSub.Delta, bestSub.Mean, bestSub.Score)
	minInt := panoseam.MinScore(cands)
	minSub := panoseam.MinSubScore(sub)
	minHigh := 1.0
	for _, c := range cands {
		if c.HighFrac < minHigh {
			minHigh = c.HighFrac
		}
	}
	fmt.Printf("所有切分点最小评分 : 整数 %.2f / 亚像素 %.2f（>1.6 表示不存在干净切分点）\n", minInt, minSub)
	fmt.Printf("最优切分点高差异行占比: 最小 %.2f（接近 1 = 存在贯穿全高的内容阶跃）\n", minHigh)

	// 4. 沿纬线轨道的运动连续性与绕球一周误差。
	fmt.Println("\n== 纬线轨道连续性（绕球一周）==")
	lats := []float64{0, radians(45), radians(-45), radians(60), radians(-60)}
	var totalOutliers, seamOutlierLats int
	for _, lat := range lats {
		orb := panoseam.RunOrbit(img, g, lat, o.orbitSteps)
		totalOutliers += orb.OutlierSteps
		if orb.SeamStepRatio > 2.0 {
			seamOutlierLats++
		}
		fmt.Printf("lat %+6.1f°: 转角和/理论=%.6f/%.6f 相对误差 %.3e | 位置闭合最大 %.3e | "+
			"颜色闭合 均值 %.3f 最大 %.3f | 步差分 中位 %.3f P95 %.3f | 跨缝步 %.3f (%.2fx中位) 离群步 %d\n",
			orb.LatDeg, orb.AngleSum, orb.AngleTheory, orb.AngleRelErr,
			orb.ClosePosMax, orb.CloseColorMean, orb.CloseColorMax,
			orb.StepMedian, orb.StepP95, orb.SeamStep, orb.SeamStepRatio, orb.OutlierSteps)
	}

	// 5. 启发式诊断。
	fmt.Println("\n== 诊断（启发式）==")
	// 三类信号联合判别：
	//  A) 接缝像素阶跃的绝对水平（色阶量级，与内部纹理梯度无关）；
	//  B) 轨道上跨缝步相对中位步差分的倍数与离群步数量；
	//  C) 整数/亚像素移位能否把切分点误差压回内部梯度。
	// 内容接缝在所有切分点都存在，故 (A)(B) 显著且 (C) 不成立；
	// 网格错位可被对应位移修复，(C) 成立。
	const healScore = 1.25 // 最优切分点评分降到 1.25 以内即与内部无实质差别
	intHeal := best.Score <= healScore && best.Score < cands[maxShift].Score
	subHeal := bestSub.Score <= healScore && bestSub.Score < sub[len(sub)/2].Score
	contentIrreparable := minHigh > 0.8
	hasJump := seam.SeamNearest.Median > 2.5*baseMed || seamOutlierLats >= 4
	switch {
	case !hasJump:
		fmt.Println("接缝处差异与图像内部基线相当，未检测到明显垂直跳线。")
	case seamOutlierLats >= 4:
		// 跨缝离群步在多数纬线上复现，是贯穿全高的内容不连续；
		// 换切分点只能把它移到别处，无法消除，故优先于移位可修复判据。
		fmt.Printf("跳线属于内容接缝（所有切分点最小评分仍为 %.2f/%.2f，无干净切分点；轨道离群步 %d 个）：左右内容不构成 2π 周期，平移无法修复，需补绘/融合。\n",
			minInt, minSub, totalOutliers)
	case contentIrreparable:
		fmt.Printf("跳线属于内容接缝（贯穿全高色阶，高差异行占比 %.2f）：平移无法修复，需补绘/融合。\n", minHigh)
	case intHeal:
		fmt.Printf("跳线来自投影坐标错位：在 shift=%+d 列处切开可使接缝差异回到内部基线，建议整数列重排。\n", best.Shift)
	case subHeal:
		fmt.Printf("跳线来自亚像素网格相位错误：delta=%+.2f px 重采样后回到基线，建议按此位移经球面重采样修复。\n", bestSub.Delta)
	default:
		fmt.Printf("跳线特征不明确，建议结合上方最小评分与轨道离群步人工复核。\n")
	}

	if o.phaseModel != "" {
		var model panoseam.SphereModel
		switch o.phaseModel {
		case "periodic":
			model = panoseam.PeriodicModel
		case "fine":
			model = panoseam.FineModel
		default:
			fmt.Printf("\n未知参照模型 %q（可选 periodic|fine）\n", o.phaseModel)
			return
		}
		ph := panoseam.EstimateGridPhase(img, g, 1.0, 0.05, o.rowStride*2, model)
		fmt.Println("\n== 网格相位拟合（参照模型）==")
		fmt.Printf("估计经度位移 %.3f px；标准约定残差 %.3f，最优残差 %.3f\n",
			ph.EstimatedShiftPx, ph.ResidualAtZero, ph.ResidualAtBest)
	}
}

func radians(deg float64) float64 { return deg * 3.141592653589793 / 180 }
