package stereo360

import (
	"image"
	"math"
)

// View is one color/depth image with its projection, pose, and optical
// center. A stereo eye may contain one ERP panorama or six cube faces. Each
// face may have its own center, which is required to model viewport-dependent
// projection errors.
type View struct {
	Name       string
	Projection Projection
	Rotation   Quat // local-to-world
	Center     Vec3 // world-space projection center
	Color      image.Image
	Depth      []float64 // radial distance from Center, row-major
}

// Eye is a collection of views belonging to one eye. Overlapping views are
// resolved by the nearest surface in common target space.
type Eye struct {
	Name  string
	Views []View
}

// Target is a spherical ERP viewport centered at Center. Left and right eyes
// are normally reprojected to the midpoint of their optical centers.
type Target struct {
	Width, Height int
	Center        Vec3
	Rotation      Quat // local-to-world
}

func (t Target) validate() error {
	if t.Width <= 0 || t.Height <= 0 {
		return errf("target size must be positive, got %dx%d", t.Width, t.Height)
	}
	return nil
}

func (t Target) ray(x, y int) Vec3 {
	p := Projection{Kind: ProjectionERP, Width: t.Width, Height: t.Height}
	d, _ := p.Ray(float64(x)+0.5, float64(y)+0.5)
	return t.Rotation.Rotate(d)
}

// Options controls reprojection and diagnostics. Zero values select defaults.
type Options struct {
	SplatRadius       int
	MinDepth          float64
	MaxDepth          float64 // zero means unlimited
	DepthEpsilon      float64
	SeamBandPixels    float64
	ColorMismatch     float64 // normalized mean RGB difference, 0..1
	DepthMismatch     float64 // relative target-depth difference, 0..1
	DisparityWarnPx   float64 // flags implausibly large expected parallax
	DisocclusionDepth float64 // relative depth jump required at missing pixels
}

func (o Options) withDefaults() Options {
	if o.SplatRadius < 0 {
		o.SplatRadius = 0
	}
	if o.MinDepth <= 0 {
		o.MinDepth = 1e-6
	}
	if o.DepthEpsilon <= 0 {
		o.DepthEpsilon = 1e-4
	}
	if o.SeamBandPixels <= 0 {
		o.SeamBandPixels = 2
	}
	if o.ColorMismatch <= 0 {
		o.ColorMismatch = 0.08
	}
	if o.DepthMismatch <= 0 {
		o.DepthMismatch = 0.02
	}
	if o.DisparityWarnPx <= 0 {
		o.DisparityWarnPx = 8
	}
	if o.DisocclusionDepth <= 0 {
		o.DisocclusionDepth = 0.08
	}
	return o
}

// EyeProjection is one eye resampled onto a common spherical target.
type EyeProjection struct {
	Target      Target
	Image       *image.NRGBA
	Depth       []float64 // target radial depth; zero when invalid
	Valid       []bool
	SourceView  []int32
	SourceX     []float32
	SourceY     []float32
	SourceFace  []CubeFace
	ViewCenters []Vec3
	Seam        []bool // nearest chosen source sample lies on a cube seam
}

func newEyeProjection(target Target) *EyeProjection {
	n := target.Width * target.Height
	p := &EyeProjection{
		Target:     target,
		Image:      image.NewNRGBA(image.Rect(0, 0, target.Width, target.Height)),
		Depth:      make([]float64, n),
		Valid:      make([]bool, n),
		SourceView: make([]int32, n),
		SourceX:    make([]float32, n),
		SourceY:    make([]float32, n),
		SourceFace: make([]CubeFace, n),
		Seam:       make([]bool, n),
	}
	for i := range p.SourceView {
		p.SourceView[i] = -1
	}
	return p
}

// Point returns the world-space surface point represented by a target pixel.
func (p *EyeProjection) Point(x, y int) (Vec3, bool) {
	if p == nil || x < 0 || y < 0 || x >= p.Target.Width || y >= p.Target.Height {
		return Vec3{}, false
	}
	i := y*p.Target.Width + x
	if !p.Valid[i] {
		return Vec3{}, false
	}
	return p.Target.Center.Add(p.Target.ray(x, y).Scale(p.Depth[i])), true
}

func finitePositive(v, minV float64) bool {
	return v > minV && !math.IsNaN(v) && !math.IsInf(v, 0)
}
