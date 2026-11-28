package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"github.com/lsafjasf/20261129"
)

type cliOutput struct {
	Width  int                   `json:"width"`
	Height int                   `json:"height"`
	Stats  stereo360.StereoStats `json:"stats"`
	Masks  map[string]string     `json:"masks"`
}

type directFlags struct {
	left, leftDepth   string
	right, rightDepth string
	width, height     int
	baseline          float64
	depthScale        float64
	depthOffset       float64
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "stereo360:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "", "JSON scene with ERP or cubemap views")
	leftPath := flag.String("left", "", "left eye color image")
	leftDepth := flag.String("left-depth", "", "left eye radial depth image")
	rightPath := flag.String("right", "", "right eye color image")
	rightDepth := flag.String("right-depth", "", "right eye radial depth image")
	width := flag.Int("width", 0, "target ERP width (defaults to input width)")
	height := flag.Int("height", 0, "target ERP height (defaults to input height)")
	baseline := flag.Float64("baseline", 0.064, "left/right optical center separation in meters")
	depthScale := flag.Float64("depth-scale", 0.001, "depth = offset + raw*scale for direct ERP mode")
	depthOffset := flag.Float64("depth-offset", 0, "depth = offset + raw*scale for direct ERP mode")
	splatRadius := flag.Int("splat-radius", 0, "forward reprojection dilation radius in target pixels")
	seamBand := flag.Float64("seam-band", 0, "source seam band in pixels (0 uses default)")
	colorMismatch := flag.Float64("color-mismatch", 0, "normalized RGB seam residual threshold")
	depthMismatch := flag.Float64("depth-mismatch", 0, "relative depth residual threshold")
	outDir := flag.String("out", "", "output directory")
	flag.Parse()

	var (
		left, right stereo360.Eye
		target      stereo360.Target
		opts        = stereo360.Options{SplatRadius: *splatRadius}
		output      string
		err         error
	)
	if *seamBand > 0 {
		opts.SeamBandPixels = *seamBand
	}
	if *colorMismatch > 0 {
		opts.ColorMismatch = *colorMismatch
	}
	if *depthMismatch > 0 {
		opts.DepthMismatch = *depthMismatch
	}
	if *configPath != "" {
		left, right, target, opts, output, err = loadScene(*configPath)
		if err != nil {
			return err
		}
		if output == "" {
			output = "stereo360-output"
		} else if !filepath.IsAbs(output) {
			output = filepath.Join(filepath.Dir(*configPath), output)
		}
	} else {
		if *leftPath == "" || *leftDepth == "" || *rightPath == "" || *rightDepth == "" {
			return fmt.Errorf("provide -config or all of -left, -left-depth, -right, -right-depth")
		}
		left, right, target, err = directScene(directFlags{
			left: *leftPath, leftDepth: *leftDepth,
			right: *rightPath, rightDepth: *rightDepth,
			width: *width, height: *height,
			baseline: *baseline, depthScale: *depthScale, depthOffset: *depthOffset,
		})
		if err != nil {
			return err
		}
		output = "stereo360-output"
	}
	if *outDir != "" {
		output = *outDir
	}
	if output == "" {
		output = "stereo360-output"
	}
	a, err := stereo360.InspectParallax(left, right, target, opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return err
	}
	return writeDiagnostics(output, a)
}

func directScene(f directFlags) (stereo360.Eye, stereo360.Eye, stereo360.Target, error) {
	leftImg, err := readImage(f.left)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, err
	}
	rightImg, err := readImage(f.right)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, err
	}
	sourceW, sourceH := leftImg.Bounds().Dx(), leftImg.Bounds().Dy()
	targetW, targetH := f.width, f.height
	if targetW == 0 {
		targetW = sourceW
	}
	if targetH == 0 {
		targetH = sourceH
	}
	if targetW <= 0 || targetH <= 0 {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, fmt.Errorf("invalid target size %dx%d", targetW, targetH)
	}
	proj := stereo360.Projection{Kind: stereo360.ProjectionERP, Width: sourceW, Height: sourceH}
	depthCfg := depthConfig{Scale: f.depthScale, Offset: f.depthOffset}
	leftDepth, err := readDepth(f.leftDepth, sourceW, sourceH, depthCfg)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, err
	}
	rightW, rightH := rightImg.Bounds().Dx(), rightImg.Bounds().Dy()
	rightDepth, err := readDepth(f.rightDepth, rightW, rightH, depthCfg)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, err
	}
	half := f.baseline / 2
	left := stereo360.Eye{Name: "left", Views: []stereo360.View{{
		Name: "erp", Projection: proj, Center: stereo360.Vec3{X: -half},
		Color: leftImg, Depth: leftDepth,
	}}}
	right := stereo360.Eye{Name: "right", Views: []stereo360.View{{
		Name: "erp", Projection: stereo360.Projection{Kind: stereo360.ProjectionERP, Width: rightW, Height: rightH},
		Center: stereo360.Vec3{X: half},
		Color:  rightImg, Depth: rightDepth,
	}}}
	return left, right, stereo360.Target{Width: targetW, Height: targetH}, nil
}

func writeDiagnostics(dir string, a *stereo360.StereoAnalysis) error {
	images := []struct {
		name string
		img  image.Image
	}{
		{"left.png", a.Left.Image},
		{"right.png", a.Right.Image},
		{"labels.png", stereo360.LabelImage(a)},
		{"occlusion.png", stereo360.OcclusionMaskImage(a.OcclusionMask, a.Width, a.Height)},
		{"unrecoverable.png", stereo360.MaskImage(a.UnrecoverableMask, a.Width, a.Height)},
		{"disocclusion.png", stereo360.MaskImage(a.DisocclusionMask, a.Width, a.Height)},
		{"seams.png", stereo360.MaskImage(a.SeamMask, a.Width, a.Height)},
		{"preview.png", stereo360.AnnotatePreview(a)},
	}
	report := cliOutput{Width: a.Width, Height: a.Height, Stats: a.Stats, Masks: map[string]string{}}
	for _, item := range images {
		if err := writePNG(filepath.Join(dir, item.name), item.img); err != nil {
			return err
		}
		report.Masks[item.name] = item.name
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "report.json"), append(data, '\n'), 0o644)
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
