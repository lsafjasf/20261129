package stereo360

import (
	"fmt"
	"image"
	"math"
)

// Label is the per-pixel stereo diagnosis.
type Label uint8

const (
	LabelInvalid Label = iota
	LabelNormalStereo
	LabelFaceSeamMisalignment
	LabelReprojectionMismatch
	LabelOccluded
)

func (l Label) String() string {
	switch l {
	case LabelNormalStereo:
		return "normal_stereo"
	case LabelFaceSeamMisalignment:
		return "face_seam_misalignment"
	case LabelReprojectionMismatch:
		return "reprojection_mismatch"
	case LabelOccluded:
		return "occluded"
	default:
		return "invalid"
	}
}

// Occlusion bits describe missing target samples.
const (
	OcclusionLeft          uint8 = 1 << 0
	OcclusionRight         uint8 = 1 << 1
	OcclusionDisocclusion  uint8 = 1 << 2
	OcclusionUnrecoverable uint8 = 1 << 3
)

// StereoStats summarizes a parallax inspection.
type StereoStats struct {
	Pixels                 int     `json:"pixels"`
	BothValid              int     `json:"both_valid"`
	NormalStereo           int     `json:"normal_stereo"`
	FaceSeamMisalignment   int     `json:"face_seam_misalignment"`
	ReprojectionMismatch   int     `json:"reprojection_mismatch"`
	Occluded               int     `json:"occluded"`
	Disocclusion           int     `json:"disocclusion"`
	Unrecoverable          int     `json:"unrecoverable"`
	SeamCandidates         int     `json:"seam_candidates"`
	MeanParallaxPx         float64 `json:"mean_parallax_px"`
	MaxParallaxPx          float64 `json:"max_parallax_px"`
	ParallaxWarnings       int     `json:"parallax_warnings"`
	MeanAbsoluteColorDelta float64 `json:"mean_abs_color_delta"`
}

// StereoAnalysis is the result of per-eye reprojection and parallax checks.
type StereoAnalysis struct {
	Width, Height      int
	Left, Right        *EyeProjection
	DisparityPx        []float64
	VerticalParallaxPx []float64
	ParallaxRadians    []float64
	ColorDelta         []float64
	DepthDelta         []float64
	Labels             []Label
	SeamMask           []bool
	MisalignmentMask   []bool
	OcclusionMask      []uint8
	DisocclusionMask   []bool
	UnrecoverableMask  []bool
	ParallaxWarnMask   []bool
	Stats              StereoStats
}

// InspectParallax reprojects both eyes to a common spherical target and
// classifies every pixel. It is the main entry point for a stereo pair.
func InspectParallax(left, right Eye, target Target, opts Options) (*StereoAnalysis, error) {
	lp, err := ReprojectEye(left, target, opts)
	if err != nil {
		return nil, fmt.Errorf("left eye: %w", err)
	}
	rp, err := ReprojectEye(right, target, opts)
	if err != nil {
		return nil, fmt.Errorf("right eye: %w", err)
	}
	return CheckParallax(lp, rp, opts)
}

// CheckParallax compares two already-reprojected eyes. The expected stereo
// parallax is computed from the actual source centers and the common target
// surface. Therefore a large but geometrically consistent near-object
// parallax is still LabelNormalStereo. A discontinuous residual exactly on a
// cube seam is LabelFaceSeamMisalignment.
func CheckParallax(left, right *EyeProjection, opts Options) (*StereoAnalysis, error) {
	if left == nil || right == nil {
		return nil, errf("both eye projections are required")
	}
	if left.Target.Width != right.Target.Width || left.Target.Height != right.Target.Height {
		return nil, errf("eye target sizes differ: %dx%d and %dx%d",
			left.Target.Width, left.Target.Height, right.Target.Width, right.Target.Height)
	}
	opts = opts.withDefaults()
	w, h := left.Target.Width, left.Target.Height
	n := w * h
	a := &StereoAnalysis{
		Width:              w,
		Height:             h,
		Left:               left,
		Right:              right,
		DisparityPx:        make([]float64, n),
		VerticalParallaxPx: make([]float64, n),
		ParallaxRadians:    make([]float64, n),
		ColorDelta:         make([]float64, n),
		DepthDelta:         make([]float64, n),
		Labels:             make([]Label, n),
		SeamMask:           make([]bool, n),
		MisalignmentMask:   make([]bool, n),
		OcclusionMask:      make([]uint8, n),
		DisocclusionMask:   make([]bool, n),
		UnrecoverableMask:  make([]bool, n),
		ParallaxWarnMask:   make([]bool, n),
	}
	a.Stats.Pixels = n
	var parallaxSum, colorSum float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			lv, rv := left.Valid[i], right.Valid[i]
			if !lv || !rv {
				a.OcclusionMask[i] = occlusionBits(lv, rv)
				if !lv && !rv {
					a.UnrecoverableMask[i] = true
					a.OcclusionMask[i] |= OcclusionUnrecoverable
					a.Stats.Unrecoverable++
				}
				if nearDepthDiscontinuity(left, right, x, y, opts.DisocclusionDepth) {
					a.DisocclusionMask[i] = true
					a.OcclusionMask[i] |= OcclusionDisocclusion
					a.Stats.Disocclusion++
				}
				a.Labels[i] = LabelOccluded
				a.Stats.Occluded++
				continue
			}
			a.Stats.BothValid++
			cDelta := colorDifference(left.Image, right.Image, i)
			dDelta := relativeDifference(left.Depth[i], right.Depth[i])
			a.ColorDelta[i] = cDelta
			a.DepthDelta[i] = dDelta
			colorSum += cDelta

			disparity, vertical, radians := parallaxAt(left, right, x, y)
			a.DisparityPx[i] = disparity
			a.VerticalParallaxPx[i] = vertical
			a.ParallaxRadians[i] = radians
			parallaxSum += math.Abs(disparity)
			if math.Abs(disparity) > a.Stats.MaxParallaxPx {
				a.Stats.MaxParallaxPx = math.Abs(disparity)
			}
			if math.Abs(disparity) > opts.DisparityWarnPx {
				a.ParallaxWarnMask[i] = true
				a.Stats.ParallaxWarnings++
			}

			seam := left.Seam[i] || right.Seam[i]
			a.SeamMask[i] = seam
			if seam {
				a.Stats.SeamCandidates++
			}
			photometricConflict := cDelta > opts.ColorMismatch
			seamDepthConflict := dDelta > 2*opts.DepthMismatch
			conflict := photometricConflict || dDelta > opts.DepthMismatch
			edge := localDepthJump(left, x, y, opts.DisocclusionDepth) ||
				localDepthJump(right, x, y, opts.DisocclusionDepth)
			switch {
			case seam && (photometricConflict || seamDepthConflict) && !edge:
				a.Labels[i] = LabelFaceSeamMisalignment
				a.MisalignmentMask[i] = true
				a.Stats.FaceSeamMisalignment++
			case conflict:
				a.Labels[i] = LabelReprojectionMismatch
				a.Stats.ReprojectionMismatch++
			default:
				a.Labels[i] = LabelNormalStereo
				a.Stats.NormalStereo++
			}
		}
	}
	if a.Stats.BothValid > 0 {
		a.Stats.MeanParallaxPx = parallaxSum / float64(a.Stats.BothValid)
		a.Stats.MeanAbsoluteColorDelta = colorSum / float64(a.Stats.BothValid)
	}
	return a, nil
}

func occlusionBits(leftValid, rightValid bool) uint8 {
	var bits uint8
	if !leftValid {
		bits |= OcclusionLeft
	}
	if !rightValid {
		bits |= OcclusionRight
	}
	return bits
}

func colorDifference(a, b *image.NRGBA, i int) float64 {
	ap := a.Pix[i*4 : i*4+4]
	bp := b.Pix[i*4 : i*4+4]
	return (math.Abs(float64(ap[0])-float64(bp[0])) +
		math.Abs(float64(ap[1])-float64(bp[1])) +
		math.Abs(float64(ap[2])-float64(bp[2]))) / (3 * 255)
}

func relativeDifference(a, b float64) float64 {
	denom := math.Max(math.Abs(a), math.Abs(b))
	if denom < 1e-12 {
		return 0
	}
	return math.Abs(a-b) / denom
}

func parallaxAt(left, right *EyeProjection, x, y int) (horizontal, vertical, radians float64) {
	i := y*left.Target.Width + x
	dir := left.Target.ray(x, y)
	pl := left.Target.Center.Add(dir.Scale(left.Depth[i]))
	pr := right.Target.Center.Add(dir.Scale(right.Depth[i]))
	ref := pl.Add(pr).Scale(0.5)
	dl, okL := ref.Sub(sourceCenter(left, i)).Normalize()
	dr, okR := ref.Sub(sourceCenter(right, i)).Normalize()
	if !okL || !okR {
		return 0, 0, 0
	}
	inv := left.Target.Rotation
	ll := inv.InverseRotate(dl)
	lr := inv.InverseRotate(dr)
	lonL := math.Atan2(ll.X, ll.Z)
	lonR := math.Atan2(lr.X, lr.Z)
	latL := math.Asin(clamp(ll.Y, -1, 1))
	latR := math.Asin(clamp(lr.Y, -1, 1))
	horizontal = wrapAngle(lonL-lonR) / (2 * math.Pi) * float64(left.Target.Width)
	vertical = (latL - latR) / math.Pi * float64(left.Target.Height)
	radians = math.Acos(clamp(dl.Dot(dr), -1, 1))
	return horizontal, vertical, radians
}

func sourceCenter(p *EyeProjection, i int) Vec3 {
	view := int(p.SourceView[i])
	if view >= 0 && view < len(p.ViewCenters) {
		return p.ViewCenters[view]
	}
	return p.Target.Center
}

func localDepthJump(p *EyeProjection, x, y int, threshold float64) bool {
	w, h := p.Target.Width, p.Target.Height
	i := y*w + x
	base := p.Depth[i]
	for oy := -1; oy <= 1; oy++ {
		ny := y + oy
		if ny < 0 || ny >= h {
			continue
		}
		for ox := -1; ox <= 1; ox++ {
			if ox == 0 && oy == 0 {
				continue
			}
			nx := wrapX(x+ox, w)
			j := ny*w + nx
			if !p.Valid[j] {
				continue
			}
			if relativeDifference(base, p.Depth[j]) > threshold {
				return true
			}
		}
	}
	return false
}

func nearDepthDiscontinuity(left, right *EyeProjection, x, y int, threshold float64) bool {
	w, h := left.Target.Width, left.Target.Height
	minDepth, maxDepth := math.Inf(1), 0.0
	found := false
	for oy := -2; oy <= 2; oy++ {
		ny := y + oy
		if ny < 0 || ny >= h {
			continue
		}
		for ox := -2; ox <= 2; ox++ {
			nx := wrapX(x+ox, w)
			j := ny*w + nx
			if left.Valid[j] && left.Depth[j] > 0 {
				minDepth = math.Min(minDepth, left.Depth[j])
				maxDepth = math.Max(maxDepth, left.Depth[j])
				found = true
			}
			if right.Valid[j] && right.Depth[j] > 0 {
				minDepth = math.Min(minDepth, right.Depth[j])
				maxDepth = math.Max(maxDepth, right.Depth[j])
				found = true
			}
		}
	}
	return found && relativeDifference(minDepth, maxDepth) > threshold
}
