package viewtile

import (
	"errors"
	"math"
	"sort"
)

const geometryEpsilon = 1e-8

// Viewport is a roll-free perspective view over the 360 sphere. Yaw is
// positive to the right, pitch is positive upward, and both FOV values are
// full angles in degrees. HFOV and VFOV must each be in (0, 180).
type Viewport struct {
	Yaw   float64 `json:"yaw"`
	Pitch float64 `json:"pitch"`
	HFOV  float64 `json:"hfov"`
	VFOV  float64 `json:"vfov"`
}

func (v Viewport) Validate() error {
	if !finite(v.Yaw) || !finite(v.Pitch) {
		return errors.New("yaw and pitch must be finite")
	}
	if !finite(v.HFOV) || v.HFOV <= 0 || v.HFOV >= 180 {
		return errors.New("hfov must be in (0, 180) degrees")
	}
	if !finite(v.VFOV) || v.VFOV <= 0 || v.VFOV >= 180 {
		return errors.New("vfov must be in (0, 180) degrees")
	}
	return nil
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// DirectionAt returns the center ray for normalized screen coordinates in
// [-1, 1], where (-1, 1) is the top-left corner.
func (v Viewport) DirectionAt(sx, sy float64) vec3 {
	yaw := v.Yaw * math.Pi / 180
	pitch := v.Pitch * math.Pi / 180

	forward := vec3{
		x: math.Sin(yaw) * math.Cos(pitch),
		y: math.Sin(pitch),
		z: math.Cos(yaw) * math.Cos(pitch),
	}
	right := vec3{x: math.Cos(yaw), z: -math.Sin(yaw)}
	up := forward.cross(right)

	th := math.Tan(v.HFOV * math.Pi / 360)
	tv := math.Tan(v.VFOV * math.Pi / 360)
	return forward.add(right.scale(sx * th)).add(up.scale(sy * tv)).normalized()
}

// Contains reports whether a unit direction lies in the viewport frustum.
func (v Viewport) Contains(dir vec3) bool {
	dir = dir.normalized()
	if dir.norm() == 0 {
		return false
	}
	yaw := v.Yaw * math.Pi / 180
	pitch := v.Pitch * math.Pi / 180
	forward := vec3{
		x: math.Sin(yaw) * math.Cos(pitch),
		y: math.Sin(pitch),
		z: math.Cos(yaw) * math.Cos(pitch),
	}
	right := vec3{x: math.Cos(yaw), z: -math.Sin(yaw)}
	up := forward.cross(right)

	z := dir.dot(forward)
	if z <= geometryEpsilon {
		return false
	}
	h := math.Atan2(math.Abs(dir.dot(right)), z)
	vert := math.Atan2(math.Abs(dir.dot(up)), z)
	return h <= v.HFOV*math.Pi/360+geometryEpsilon &&
		vert <= v.VFOV*math.Pi/360+geometryEpsilon
}

type tileAngles struct {
	west, east   float64
	north, south float64
}

func (m *Manifest) tileAngles(t Tile) tileAngles {
	return tileAngles{
		west:  float64(t.X)/float64(m.Width)*360 - 180,
		east:  float64(t.X+t.Width)/float64(m.Width)*360 - 180,
		north: 90 - float64(t.Y)/float64(m.Height)*180,
		south: 90 - float64(t.Y+t.Height)/float64(m.Height)*180,
	}
}

func (a tileAngles) contains(dir vec3) bool {
	lon, lat := vecLonLat(dir)
	if lat < a.south-geometryEpsilon || lat > a.north+geometryEpsilon {
		return false
	}
	return longitudeWithin(lon, a.west, a.east)
}

func (a tileAngles) containsHalfOpen(dir vec3) bool {
	lon, lat := vecLonLat(dir)
	if lat < a.south-geometryEpsilon {
		return false
	}
	if lat >= a.north-geometryEpsilon {
		return a.north >= 90-geometryEpsilon && math.Abs(lat) >= 90-geometryEpsilon
	}
	if a.east-a.west >= 360-geometryEpsilon {
		return true
	}
	for _, candidate := range []float64{lon, lon + 360, lon - 360} {
		if candidate >= a.west-geometryEpsilon && candidate < a.east-geometryEpsilon {
			return true
		}
	}
	return false
}

func longitudeWithin(lon, west, east float64) bool {
	if east-west >= 360-geometryEpsilon {
		return true
	}
	for _, candidate := range []float64{lon, lon + 360, lon - 360} {
		if candidate >= west-geometryEpsilon && candidate <= east+geometryEpsilon {
			return true
		}
	}
	return false
}

// VisibleTiles returns the tiles whose spherical bounds intersect the
// viewport. The returned slice is sorted by tile ID.
func VisibleTiles(m *Manifest, viewport Viewport) ([]Tile, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if err := viewport.Validate(); err != nil {
		return nil, err
	}
	visible := make([]Tile, 0)
	for _, t := range m.Tiles {
		if m.tileIntersectsViewport(t, viewport) {
			visible = append(visible, t)
		}
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i].ID < visible[j].ID })
	return visible, nil
}

func (m *Manifest) tileIntersectsViewport(t Tile, viewport Viewport) bool {
	angles := m.tileAngles(t)
	viewportPoly := makeViewportPolygon(viewport)
	tilePoly := makeTilePolygon(angles)

	for _, vertex := range viewportPoly.vertices {
		if angles.contains(vertex) {
			return true
		}
	}
	for _, vertex := range tilePoly.vertices {
		if viewport.Contains(vertex) {
			return true
		}
	}
	for _, viewportEdge := range viewportPoly.edges {
		if meridianIntersectsArc(viewportEdge, angles.west, angles.south, angles.north) ||
			meridianIntersectsArc(viewportEdge, angles.east, angles.south, angles.north) ||
			parallelIntersectsArc(viewportEdge, angles.north, angles.west, angles.east) ||
			parallelIntersectsArc(viewportEdge, angles.south, angles.west, angles.east) {
			return true
		}
	}
	return false
}

type sphericalEdge struct {
	a, b, normal vec3
}

type sphericalPolygon struct {
	vertices []vec3
	edges    []sphericalEdge
}

func makeSphericalPolygon(vertices []vec3) sphericalPolygon {
	poly := sphericalPolygon{vertices: vertices}
	for i := range vertices {
		a, b := vertices[i], vertices[(i+1)%len(vertices)]
		poly.edges = append(poly.edges, sphericalEdge{
			a: a, b: b, normal: a.cross(b).normalized(),
		})
	}
	return poly
}

func makeViewportPolygon(viewport Viewport) sphericalPolygon {
	return makeSphericalPolygon([]vec3{
		viewport.DirectionAt(-1, 1),
		viewport.DirectionAt(1, 1),
		viewport.DirectionAt(1, -1),
		viewport.DirectionAt(-1, -1),
	})
}

func makeTilePolygon(a tileAngles) sphericalPolygon {
	vertices := []vec3{
		vecFromLonLat(a.west, a.north),
		vecFromLonLat(a.east, a.north),
		vecFromLonLat(a.east, a.south),
		vecFromLonLat(a.west, a.south),
	}
	return makeSphericalPolygon(vertices)
}

func meridianIntersectsArc(edge sphericalEdge, lon, south, north float64) bool {
	lonRad := lon * math.Pi / 180
	meridianNormal := vec3{x: math.Cos(lonRad), z: -math.Sin(lonRad)}
	line := edge.normal.cross(meridianNormal)
	if line.norm() < 1e-12 {
		return false
	}
	line = line.normalized()
	for _, point := range []vec3{line, line.scale(-1)} {
		if !onArc(edge, point) {
			continue
		}
		pointLon, lat := vecLonLat(point)
		if lat < south-geometryEpsilon || lat > north+geometryEpsilon {
			continue
		}
		if math.Abs(lat) >= 90-geometryEpsilon || longitudesEqual(pointLon, lon) {
			return true
		}
	}
	return false
}

func parallelIntersectsArc(edge sphericalEdge, lat, west, east float64) bool {
	latRad := lat * math.Pi / 180
	cosLat, sinLat := math.Cos(latRad), math.Sin(latRad)
	amplitude := math.Hypot(edge.normal.x, edge.normal.z) * cosLat
	if amplitude < 1e-12 {
		return false
	}
	rhs := -edge.normal.y * sinLat / amplitude
	if rhs < -1-1e-9 || rhs > 1+1e-9 {
		return false
	}
	rhs = clamp(rhs, -1, 1)
	phase := math.Atan2(edge.normal.z, edge.normal.x)
	base := math.Asin(rhs)
	for _, angle := range []float64{base, math.Pi - base} {
		lon := (angle - phase) * 180 / math.Pi
		point := vecFromLonLat(lon, lat)
		if onArc(edge, point) && longitudeWithin(lon, west, east) {
			return true
		}
	}
	return false
}

func longitudesEqual(a, b float64) bool {
	diff := math.Mod(a-b+180, 360)
	if diff < 0 {
		diff += 360
	}
	diff -= 180
	return math.Abs(diff) <= 1e-6
}

func onArc(edge sphericalEdge, point vec3) bool {
	if math.Abs(point.dot(edge.normal)) > 1e-6 {
		return false
	}
	sideA := edge.a.cross(point).dot(edge.normal)
	sideB := point.cross(edge.b).dot(edge.normal)
	return sideA >= -1e-7 && sideB >= -1e-7
}
