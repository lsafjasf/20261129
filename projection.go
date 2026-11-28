package stereo360

import (
	"fmt"
	"math"
)

// ProjectionKind identifies the mapping from image coordinates to rays.
type ProjectionKind string

const (
	ProjectionERP  ProjectionKind = "erp"
	ProjectionCube ProjectionKind = "cube"
)

// CubeFace identifies one face of a 90-degree cubemap.
type CubeFace uint8

const (
	FacePosX CubeFace = iota
	FaceNegX
	FacePosY
	FaceNegY
	FacePosZ
	FaceNegZ
)

func (f CubeFace) String() string {
	switch f {
	case FacePosX:
		return "+x"
	case FaceNegX:
		return "-x"
	case FacePosY:
		return "+y"
	case FaceNegY:
		return "-y"
	case FacePosZ:
		return "+z"
	case FaceNegZ:
		return "-z"
	default:
		return fmt.Sprintf("face(%d)", int(f))
	}
}

// Projection describes a sampled viewport. ERP pixel x=0 is longitude -pi,
// while cube face pixel (0,0) is the top-left corner of that face.
type Projection struct {
	Kind   ProjectionKind
	Width  int
	Height int
	Face   CubeFace // ProjectionCube only
}

func (p Projection) Validate() error {
	if p.Width <= 0 || p.Height <= 0 {
		return fmt.Errorf("projection size must be positive, got %dx%d", p.Width, p.Height)
	}
	switch p.Kind {
	case ProjectionERP:
		return nil
	case ProjectionCube:
		if p.Face < FacePosX || p.Face > FaceNegZ {
			return fmt.Errorf("invalid cube face %d", p.Face)
		}
		return nil
	default:
		return fmt.Errorf("unsupported projection kind %q", p.Kind)
	}
}

// Ray returns a unit direction for a point in image coordinates. Pixel
// centers are at integer coordinates plus 0.5.
func (p Projection) Ray(x, y float64) (Vec3, bool) {
	if p.Width <= 0 || p.Height <= 0 || math.IsNaN(x) || math.IsNaN(y) {
		return Vec3{}, false
	}
	switch p.Kind {
	case ProjectionERP:
		lon := (x/float64(p.Width))*2*math.Pi - math.Pi
		lat := math.Pi/2 - (y/float64(p.Height))*math.Pi
		cp := math.Cos(lat)
		return Vec3{cp * math.Sin(lon), math.Sin(lat), cp * math.Cos(lon)}, true
	case ProjectionCube:
		u := 2*x/float64(p.Width) - 1
		v := 1 - 2*y/float64(p.Height)
		f, r, up := cubeBasis(p.Face)
		return f.Add(r.Scale(u)).Add(up.Scale(v)).Normalize()
	default:
		return Vec3{}, false
	}
}

// Project maps a world direction into this projection's image coordinates.
// Coordinates at the right/bottom/boundary may equal Width or Height.
func (p Projection) Project(dir Vec3) (x, y float64, ok bool) {
	d, ok := dir.Normalize()
	if !ok {
		return 0, 0, false
	}
	switch p.Kind {
	case ProjectionERP:
		lon := math.Atan2(d.X, d.Z)
		lat := math.Asin(clamp(d.Y, -1, 1))
		return (lon/(2*math.Pi) + 0.5) * float64(p.Width),
			(0.5 - lat/math.Pi) * float64(p.Height), true
	case ProjectionCube:
		f, r, up := cubeBasis(p.Face)
		depth := d.Dot(f)
		if depth <= 1e-12 {
			return 0, 0, false
		}
		u := d.Dot(r) / depth
		v := d.Dot(up) / depth
		return (u + 1) * float64(p.Width) / 2,
			(1 - v) * float64(p.Height) / 2, true
	default:
		return 0, 0, false
	}
}

// InBounds reports whether image coordinates are inside the viewport.
func (p Projection) InBounds(x, y float64) bool {
	return x >= 0 && y >= 0 && x < float64(p.Width) && y < float64(p.Height)
}

// BoundaryBand reports whether a source pixel lies within band pixels of a
// physical cube-face edge. ERP views use angular cube-seam detection instead,
// because their face edges are interior curves rather than image borders.
func (p Projection) BoundaryBand(x, y, band float64) bool {
	if band < 0 {
		band = 0
	}
	switch p.Kind {
	case ProjectionCube:
		return x < band || y < band ||
			x >= float64(p.Width)-band || y >= float64(p.Height)-band
	case ProjectionERP:
		d, ok := p.Ray(x, y)
		return ok && IsCubeSeam(d, band/float64(p.Width)*2*math.Pi)
	default:
		return false
	}
}

// IsCubeSeam reports whether dir lies close to an edge shared by two cube
// faces. tolerance is an angular distance on the unit sphere in radians.
func IsCubeSeam(dir Vec3, tolerance float64) bool {
	d, ok := dir.Normalize()
	if !ok {
		return false
	}
	a := math.Abs(d.X)
	b := math.Abs(d.Y)
	c := math.Abs(d.Z)
	maxAbs := math.Max(a, math.Max(b, c))
	second := a + b + c - maxAbs - math.Min(a, math.Min(b, c))
	if maxAbs < 1e-12 {
		return false
	}
	t := math.Tan(math.Pi/4 - math.Max(tolerance, 0))
	return second/maxAbs >= t
}

// CubeFaceOf returns the cubemap face whose axis dominates dir.
func CubeFaceOf(dir Vec3) CubeFace {
	x, y, z := math.Abs(dir.X), math.Abs(dir.Y), math.Abs(dir.Z)
	if x >= y && x >= z {
		if dir.X >= 0 {
			return FacePosX
		}
		return FaceNegX
	}
	if y >= x && y >= z {
		if dir.Y >= 0 {
			return FacePosY
		}
		return FaceNegY
	}
	if dir.Z >= 0 {
		return FacePosZ
	}
	return FaceNegZ
}

func cubeBasis(face CubeFace) (forward, right, up Vec3) {
	switch face {
	case FacePosX:
		return Vec3{1, 0, 0}, Vec3{0, 0, -1}, Vec3{0, 1, 0}
	case FaceNegX:
		return Vec3{-1, 0, 0}, Vec3{0, 0, 1}, Vec3{0, 1, 0}
	case FacePosY:
		return Vec3{0, 1, 0}, Vec3{1, 0, 0}, Vec3{0, 0, -1}
	case FaceNegY:
		return Vec3{0, -1, 0}, Vec3{1, 0, 0}, Vec3{0, 0, 1}
	case FacePosZ:
		return Vec3{0, 0, 1}, Vec3{1, 0, 0}, Vec3{0, 1, 0}
	case FaceNegZ:
		return Vec3{0, 0, -1}, Vec3{-1, 0, 0}, Vec3{0, 1, 0}
	default:
		return Vec3{}, Vec3{}, Vec3{}
	}
}
