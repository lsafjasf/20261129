package viewtile

import "math"

type vec3 struct {
	x float64
	y float64
	z float64
}

func (v vec3) add(o vec3) vec3 {
	return vec3{v.x + o.x, v.y + o.y, v.z + o.z}
}

func (v vec3) sub(o vec3) vec3 {
	return vec3{v.x - o.x, v.y - o.y, v.z - o.z}
}

func (v vec3) scale(s float64) vec3 {
	return vec3{v.x * s, v.y * s, v.z * s}
}

func (v vec3) dot(o vec3) float64 {
	return v.x*o.x + v.y*o.y + v.z*o.z
}

func (v vec3) cross(o vec3) vec3 {
	return vec3{
		x: v.y*o.z - v.z*o.y,
		y: v.z*o.x - v.x*o.z,
		z: v.x*o.y - v.y*o.x,
	}
}

func (v vec3) norm() float64 {
	return math.Sqrt(v.dot(v))
}

func (v vec3) normalized() vec3 {
	n := v.norm()
	if n < 1e-15 {
		return vec3{}
	}
	return v.scale(1 / n)
}

func vecFromLonLat(lon, lat float64) vec3 {
	lonRad := lon * math.Pi / 180
	latRad := lat * math.Pi / 180
	cosLat := math.Cos(latRad)
	return vec3{
		x: cosLat * math.Sin(lonRad),
		y: math.Sin(latRad),
		z: cosLat * math.Cos(lonRad),
	}
}

func vecLonLat(v vec3) (lon, lat float64) {
	v = v.normalized()
	lat = math.Asin(clamp(v.y, -1, 1)) * 180 / math.Pi
	lon = math.Atan2(v.x, v.z) * 180 / math.Pi
	return lon, lat
}

func clamp(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
