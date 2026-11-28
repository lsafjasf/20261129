package main

import (
	"fmt"
	"image"
	"image/color"
	"os"
)

func readImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open image %s: %w", path, err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image %s: %w", path, err)
	}
	return img, nil
}

func readDepth(path string, width, height int, cfg depthConfig) ([]float64, error) {
	img, err := readImage(path)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if b.Dx() != width || b.Dy() != height {
		return nil, fmt.Errorf("depth %s is %dx%d, want %dx%d", path, b.Dx(), b.Dy(), width, height)
	}
	rawMax := rawDepthMax(img)
	depth := make([]float64, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			raw := rawDepthAt(img, b.Min.X+x, b.Min.Y+y)
			if cfg.Invert {
				raw = rawMax - raw
			}
			var d float64
			if cfg.Max > cfg.Min {
				d = cfg.Min + raw/rawMax*(cfg.Max-cfg.Min)
			} else {
				scale := cfg.Scale
				if scale == 0 {
					scale = 1
				}
				d = cfg.Offset + raw*scale
			}
			depth[y*width+x] = d
		}
	}
	return depth, nil
}

func rawDepthMax(img image.Image) float64 {
	switch img.(type) {
	case *image.Gray16, *image.RGBA64, *image.NRGBA64:
		return 65535
	default:
		return 255
	}
}

func rawDepthAt(img image.Image, x, y int) float64 {
	switch src := img.(type) {
	case *image.Gray16:
		return float64(src.Gray16At(x, y).Y)
	case *image.Gray:
		return float64(src.GrayAt(x, y).Y)
	case *image.NRGBA:
		c := src.NRGBAAt(x, y)
		return float64((299*uint32(c.R) + 587*uint32(c.G) + 114*uint32(c.B)) / 1000)
	case *image.RGBA:
		c := src.RGBAAt(x, y)
		return float64((299*uint32(c.R) + 587*uint32(c.G) + 114*uint32(c.B)) / 1000)
	default:
		if _, ok := img.(*image.NRGBA64); ok {
			c := color.Gray16Model.Convert(img.At(x, y)).(color.Gray16)
			return float64(c.Y)
		}
		if _, ok := img.(*image.RGBA64); ok {
			c := color.Gray16Model.Convert(img.At(x, y)).(color.Gray16)
			return float64(c.Y)
		}
		c := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
		return float64(c.Y)
	}
}
