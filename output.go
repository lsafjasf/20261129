package stereo360

import (
	"image"
	"image/color"
)

// MaskImage renders a boolean mask as opaque white pixels on black.
func MaskImage(mask []bool, width, height int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			i := y*width + x
			if i < len(mask) && mask[i] {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	return img
}

// OcclusionMaskImage renders occlusion bits. Magenta is unrecoverable,
// red is missing from both eyes, cyan is missing from the left eye, and
// yellow is missing from the right eye. Dark blue marks a disocclusion that
// is covered by at least one eye.
func OcclusionMaskImage(bits []uint8, width, height int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			i := y*width + x
			var c color.NRGBA
			if i < len(bits) {
				c = occlusionColor(bits[i])
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func occlusionColor(bits uint8) color.NRGBA {
	switch {
	case bits&OcclusionUnrecoverable != 0:
		return color.NRGBA{R: 255, G: 0, B: 255, A: 255}
	case bits&OcclusionLeft != 0 && bits&OcclusionRight != 0:
		return color.NRGBA{R: 255, G: 30, B: 30, A: 255}
	case bits&OcclusionLeft != 0:
		return color.NRGBA{R: 0, G: 230, B: 255, A: 255}
	case bits&OcclusionRight != 0:
		return color.NRGBA{R: 255, G: 220, B: 0, A: 255}
	case bits&OcclusionDisocclusion != 0:
		return color.NRGBA{R: 20, G: 70, B: 255, A: 255}
	default:
		return color.NRGBA{}
	}
}

// LabelImage renders the stereo diagnosis with diagnostic colors.
func LabelImage(a *StereoAnalysis) image.Image {
	if a == nil {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}
	img := image.NewNRGBA(image.Rect(0, 0, a.Width, a.Height))
	for i, label := range a.Labels {
		x, y := i%a.Width, i/a.Width
		img.SetNRGBA(x, y, labelColor(label))
	}
	return img
}

func labelColor(label Label) color.NRGBA {
	switch label {
	case LabelNormalStereo:
		return color.NRGBA{R: 20, G: 120, B: 55, A: 255}
	case LabelFaceSeamMisalignment:
		return color.NRGBA{R: 255, G: 105, B: 0, A: 255}
	case LabelReprojectionMismatch:
		return color.NRGBA{R: 255, G: 210, B: 0, A: 255}
	case LabelOccluded:
		return color.NRGBA{R: 30, G: 50, B: 130, A: 255}
	default:
		return color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	}
}

// AnnotatePreview overlays the diagnosis on the reprojected left/right eye.
// Opaque red/magenta is used for missing data so holes cannot be mistaken for
// ordinary dark image content.
func AnnotatePreview(a *StereoAnalysis) image.Image {
	if a == nil || a.Left == nil || a.Right == nil {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}
	img := image.NewNRGBA(image.Rect(0, 0, a.Width, a.Height))
	for y := 0; y < a.Height; y++ {
		for x := 0; x < a.Width; x++ {
			i := y*a.Width + x
			src := a.Left.Image.NRGBAAt(x, y)
			if a.Right.Valid[i] && !a.Left.Valid[i] {
				src = a.Right.Image.NRGBAAt(x, y)
			}
			if a.OcclusionMask[i] != 0 {
				src = blend(src, occlusionColor(a.OcclusionMask[i]), 0.8)
			} else if a.MisalignmentMask[i] {
				src = blend(src, labelColor(LabelFaceSeamMisalignment), 0.7)
			}
			img.SetNRGBA(x, y, src)
		}
	}
	return img
}

func blend(a, b color.NRGBA, amount float64) color.NRGBA {
	mix := func(x, y uint8) uint8 {
		return uint8(float64(x)*(1-amount) + float64(y)*amount + 0.5)
	}
	return color.NRGBA{
		R: mix(a.R, b.R),
		G: mix(a.G, b.G),
		B: mix(a.B, b.B),
		A: 255,
	}
}
