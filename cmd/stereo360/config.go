package main

import (
	"encoding/json"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/lsafjasf/20261129"
)

type sceneConfig struct {
	Target  targetConfig  `json:"target"`
	Left    eyeConfig     `json:"left"`
	Right   eyeConfig     `json:"right"`
	Depth   depthConfig   `json:"depth"`
	Options optionsConfig `json:"options"`
	Output  string        `json:"output"`
}

type targetConfig struct {
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Center []float64 `json:"center"`
	YawDeg float64   `json:"yaw_deg"`
	Pitch  float64   `json:"pitch_deg"`
	Roll   float64   `json:"roll_deg"`
}

type eyeConfig struct {
	Name  string       `json:"name"`
	Views []viewConfig `json:"views"`
}

type viewConfig struct {
	Name        string           `json:"name"`
	Image       string           `json:"image"`
	Depth       string           `json:"depth"`
	Projection  projectionConfig `json:"projection"`
	Center      []float64        `json:"center"`
	YawDeg      float64          `json:"yaw_deg"`
	PitchDeg    float64          `json:"pitch_deg"`
	RollDeg     float64          `json:"roll_deg"`
	DepthConfig *depthConfig     `json:"depth_options"`
}

type projectionConfig struct {
	Kind   string `json:"kind"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Face   string `json:"face"`
}

type depthConfig struct {
	Scale  float64 `json:"scale"`
	Offset float64 `json:"offset"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	Invert bool    `json:"invert"`
}

type optionsConfig struct {
	SplatRadius       int      `json:"splat_radius"`
	MinDepth          *float64 `json:"min_depth"`
	MaxDepth          *float64 `json:"max_depth"`
	SeamBandPixels    *float64 `json:"seam_band_pixels"`
	ColorMismatch     *float64 `json:"color_mismatch"`
	DepthMismatch     *float64 `json:"depth_mismatch"`
	DisparityWarnPx   *float64 `json:"disparity_warn_px"`
	DisocclusionDepth *float64 `json:"disocclusion_depth"`
}

func loadScene(path string) (stereo360.Eye, stereo360.Eye, stereo360.Target, stereo360.Options, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, stereo360.Options{}, "", err
	}
	var cfg sceneConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, stereo360.Options{}, "", fmt.Errorf("decode %s: %w", path, err)
	}
	base := filepath.Dir(path)
	left, err := buildEye("left", cfg.Left, base, cfg.Depth)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, stereo360.Options{}, "", err
	}
	right, err := buildEye("right", cfg.Right, base, cfg.Depth)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, stereo360.Options{}, "", err
	}
	target, centerPresent, err := buildTarget(cfg.Target)
	if err != nil {
		return stereo360.Eye{}, stereo360.Eye{}, stereo360.Target{}, stereo360.Options{}, "", err
	}
	if target.Width == 0 || target.Height == 0 {
		if len(left.Views) > 0 {
			target.Width = left.Views[0].Projection.Width
			target.Height = left.Views[0].Projection.Height
		}
	}
	if !centerPresent {
		target.Center = meanCenter(left, right)
	}
	return left, right, target, cfg.Options.build(), cfg.Output, nil
}

func buildTarget(cfg targetConfig) (stereo360.Target, bool, error) {
	center, err := parseCenter(cfg.Center, true)
	if err != nil {
		return stereo360.Target{}, false, fmt.Errorf("target center: %w", err)
	}
	return stereo360.Target{
		Width:    cfg.Width,
		Height:   cfg.Height,
		Center:   center,
		Rotation: stereo360.QuatFromEuler(deg(cfg.YawDeg), deg(cfg.Pitch), deg(cfg.Roll)),
	}, len(cfg.Center) != 0, nil
}

func buildEye(defaultName string, cfg eyeConfig, base string, depthCfg depthConfig) (stereo360.Eye, error) {
	name := cfg.Name
	if name == "" {
		name = defaultName
	}
	eye := stereo360.Eye{Name: name}
	if len(cfg.Views) == 0 {
		return eye, fmt.Errorf("eye %q has no views", name)
	}
	for i, vc := range cfg.Views {
		view, err := buildView(vc, base, depthCfg)
		if err != nil {
			return eye, fmt.Errorf("eye %q view %d: %w", name, i, err)
		}
		eye.Views = append(eye.Views, view)
	}
	return eye, nil
}

func buildView(cfg viewConfig, base string, defaultDepth depthConfig) (stereo360.View, error) {
	if cfg.Image == "" || cfg.Depth == "" {
		return stereo360.View{}, fmt.Errorf("image and depth are required")
	}
	img, err := readImage(resolve(base, cfg.Image))
	if err != nil {
		return stereo360.View{}, err
	}
	kind := strings.ToLower(cfg.Projection.Kind)
	if kind == "" {
		kind = string(stereo360.ProjectionERP)
	}
	proj := stereo360.Projection{
		Kind:   stereo360.ProjectionKind(kind),
		Width:  cfg.Projection.Width,
		Height: cfg.Projection.Height,
	}
	if proj.Width == 0 {
		proj.Width = img.Bounds().Dx()
	}
	if proj.Height == 0 {
		proj.Height = img.Bounds().Dy()
	}
	if kind == string(stereo360.ProjectionCube) {
		face, err := parseFace(cfg.Projection.Face)
		if err != nil {
			return stereo360.View{}, err
		}
		proj.Face = face
	}
	if err := proj.Validate(); err != nil {
		return stereo360.View{}, err
	}
	center, err := parseCenter(cfg.Center, true)
	if err != nil {
		return stereo360.View{}, fmt.Errorf("center: %w", err)
	}
	dc := defaultDepth
	if cfg.DepthConfig != nil {
		dc = *cfg.DepthConfig
	}
	depth, err := readDepth(resolve(base, cfg.Depth), proj.Width, proj.Height, dc)
	if err != nil {
		return stereo360.View{}, err
	}
	return stereo360.View{
		Name:       cfg.Name,
		Projection: proj,
		Rotation:   stereo360.QuatFromEuler(deg(cfg.YawDeg), deg(cfg.PitchDeg), deg(cfg.RollDeg)),
		Center:     center,
		Color:      img,
		Depth:      depth,
	}, nil
}

func (o optionsConfig) build() stereo360.Options {
	opt := stereo360.Options{SplatRadius: o.SplatRadius}
	set := func(dst *float64, src *float64) {
		if src != nil {
			*dst = *src
		}
	}
	set(&opt.MinDepth, o.MinDepth)
	set(&opt.MaxDepth, o.MaxDepth)
	set(&opt.SeamBandPixels, o.SeamBandPixels)
	set(&opt.ColorMismatch, o.ColorMismatch)
	set(&opt.DepthMismatch, o.DepthMismatch)
	set(&opt.DisparityWarnPx, o.DisparityWarnPx)
	set(&opt.DisocclusionDepth, o.DisocclusionDepth)
	return opt
}

func parseCenter(v []float64, optional bool) (stereo360.Vec3, error) {
	if len(v) == 0 && optional {
		return stereo360.Vec3{}, nil
	}
	if len(v) != 3 {
		return stereo360.Vec3{}, fmt.Errorf("want [x, y, z], got %v", v)
	}
	return stereo360.Vec3{X: v[0], Y: v[1], Z: v[2]}, nil
}

func parseFace(s string) (stereo360.CubeFace, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "+x", "px", "right":
		return stereo360.FacePosX, nil
	case "-x", "nx", "left":
		return stereo360.FaceNegX, nil
	case "+y", "py", "up":
		return stereo360.FacePosY, nil
	case "-y", "ny", "down":
		return stereo360.FaceNegY, nil
	case "+z", "pz", "front":
		return stereo360.FacePosZ, nil
	case "-z", "nz", "back":
		return stereo360.FaceNegZ, nil
	default:
		return 0, fmt.Errorf("invalid cube face %q", s)
	}
}

func meanCenter(left, right stereo360.Eye) stereo360.Vec3 {
	var sum stereo360.Vec3
	count := 0
	for _, eye := range []stereo360.Eye{left, right} {
		for _, view := range eye.Views {
			sum = sum.Add(view.Center)
			count++
		}
	}
	if count == 0 {
		return stereo360.Vec3{}
	}
	return sum.Scale(1 / float64(count))
}

func resolve(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func deg(v float64) float64 { return v * math.Pi / 180 }
