package lightfield

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

// GrayImage stores linear luminance in row-major order. Values are not clipped
// so that calibration and contrast checks can be performed before display.
type GrayImage struct {
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Pix    []float64 `json:"-"`
}

func NewGray(width, height int) (*GrayImage, error) {
	if width <= 0 || height <= 0 {
		return nil, errors.New("image dimensions must be positive")
	}
	return &GrayImage{Width: width, Height: height, Pix: make([]float64, width*height)}, nil
}

func (im *GrayImage) At(x, y int) (float64, error) {
	if x < 0 || x >= im.Width || y < 0 || y >= im.Height {
		return 0, fmt.Errorf("pixel (%d,%d) outside %dx%d image", x, y, im.Width, im.Height)
	}
	return im.Pix[y*im.Width+x], nil
}

func (im *GrayImage) Set(x, y int, value float64) error {
	if x < 0 || x >= im.Width || y < 0 || y >= im.Height {
		return fmt.Errorf("pixel (%d,%d) outside %dx%d image", x, y, im.Width, im.Height)
	}
	im.Pix[y*im.Width+x] = value
	return nil
}

// Sample performs bilinear interpolation at continuous sensor coordinates.
func (im *GrayImage) Sample(x, y float64) (float64, error) {
	if x < 0 || y < 0 || x > float64(im.Width-1) || y > float64(im.Height-1) {
		return 0, fmt.Errorf("sample (%.3f,%.3f) outside %dx%d image", x, y, im.Width, im.Height)
	}
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	x1, y1 := x0+1, y0+1
	if x1 >= im.Width {
		x1 = x0
	}
	if y1 >= im.Height {
		y1 = y0
	}
	fx, fy := x-float64(x0), y-float64(y0)
	v00 := im.Pix[y0*im.Width+x0]
	v10 := im.Pix[y0*im.Width+x1]
	v01 := im.Pix[y1*im.Width+x0]
	v11 := im.Pix[y1*im.Width+x1]
	top := v00*(1-fx) + v10*fx
	bottom := v01*(1-fx) + v11*fx
	return top*(1-fy) + bottom*fy, nil
}

// AddBilinear accumulates a sensor sample at continuous coordinates.
func (im *GrayImage) AddBilinear(x, y, value float64) {
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	x1, y1 := x0+1, y0+1
	if x0 < 0 || y0 < 0 || x0 >= im.Width || y0 >= im.Height {
		return
	}
	if x1 >= im.Width {
		x1 = x0
	}
	if y1 >= im.Height {
		y1 = y0
	}
	fx, fy := x-float64(x0), y-float64(y0)
	im.Pix[y0*im.Width+x0] += value * (1 - fx) * (1 - fy)
	im.Pix[y0*im.Width+x1] += value * fx * (1 - fy)
	im.Pix[y1*im.Width+x0] += value * (1 - fx) * fy
	im.Pix[y1*im.Width+x1] += value * fx * fy
}

func (im *GrayImage) Mean() float64 {
	if len(im.Pix) == 0 {
		return 0
	}
	sum := 0.0
	for _, value := range im.Pix {
		sum += value
	}
	return sum / float64(len(im.Pix))
}

func (im *GrayImage) RegionMean(x0, y0, x1, y1 int) (float64, error) {
	if x0 < 0 || y0 < 0 || x1 > im.Width || y1 > im.Height || x0 >= x1 || y0 >= y1 {
		return 0, fmt.Errorf("invalid region [%d,%d)-[%d,%d) for %dx%d image", x0, y0, x1, y1, im.Width, im.Height)
	}
	sum := 0.0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			sum += im.Pix[y*im.Width+x]
		}
	}
	return sum / float64((x1-x0)*(y1-y0)), nil
}

// LoadGrayPNG reads 8-bit, 16-bit, or color PNG data as linear luminance.
func LoadGrayPNG(path string) (*GrayImage, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	src, err := png.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	b := src.Bounds()
	out, err := NewGray(b.Dx(), b.Dy())
	if err != nil {
		return nil, err
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Pix[(y-b.Min.Y)*out.Width+(x-b.Min.X)] = colorLuminance(src.At(x, y))
		}
	}
	return out, nil
}

func colorLuminance(c color.Color) float64 {
	if gray, ok := c.(color.Gray); ok {
		return float64(gray.Y) / 255
	}
	if gray, ok := c.(color.Gray16); ok {
		return float64(gray.Y) / 65535
	}
	r, g, b, _ := c.RGBA()
	return (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)) / 65535
}

// WriteGrayPNG writes values in [0,1] as a 16-bit grayscale PNG.
func WriteGrayPNG(path string, im *GrayImage) error {
	if im.Width <= 0 || im.Height <= 0 || len(im.Pix) != im.Width*im.Height {
		return errors.New("invalid grayscale image")
	}
	dst := image.NewGray16(image.Rect(0, 0, im.Width, im.Height))
	for i, value := range im.Pix {
		if math.IsNaN(value) || value < 0 {
			value = 0
		}
		if value > 1 {
			value = 1
		}
		x, y := i%im.Width, i/im.Width
		dst.SetGray16(x, y, color.Gray16{Y: uint16(value*65535 + 0.5)})
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(file, dst); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
