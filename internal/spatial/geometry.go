package spatial

import (
	"math"
)

func add(a, b Vec3) Vec3 { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func scale(a Vec3, k float64) Vec3 {
	return Vec3{a.X * k, a.Y * k, a.Z * k}
}

func dot(a, b Vec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }

func norm(a Vec3) float64 { return math.Sqrt(dot(a, a)) }

func dist(a, b Vec3) float64 {
	d := Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z}
	return norm(d)
}

// angleDeg returns the angle in degrees between two direction vectors.
// A zero-length vector yields 180 degrees so it never silently passes.
func angleDeg(a, b Vec3) float64 {
	na, nb := norm(a), norm(b)
	if na == 0 || nb == 0 {
		return 180
	}
	cos := dot(a, b) / (na * nb)
	// Guard against floating point drift outside [-1, 1].
	if cos > 1 {
		cos = 1
	}
	if cos < -1 {
		cos = -1
	}
	return math.Acos(cos) * 180 / math.Pi
}

// PhantomPosition reconstructs where an object is actually perceived by
// taking the energy-weighted centroid of the contributing speakers.
// Speakers whose weight falls below minWeight are ignored.
func PhantomPosition(ro RenderedObject, speakers map[string]Speaker, minWeight float64) (Vec3, float64) {
	var pos Vec3
	var total float64
	for _, c := range ro.Contributions {
		if c.Weight < minWeight {
			continue
		}
		sp, ok := speakers[c.SpeakerID]
		if !ok || !sp.Active {
			continue
		}
		// Power panning uses squared weights for the energy centroid.
		w := c.Weight * c.Weight
		pos = add(pos, scale(sp.Pos, w))
		total += w
	}
	if total == 0 {
		return Vec3{}, 0
	}
	return scale(pos, 1/total), total
}

// layerRank orders layers vertically. A lower rank means a lower layer;
// rendered output must not sit below the authored minimum layer.
func layerRank(layer string) int {
	switch layer {
	case "bottom":
		return 0
	case "middle":
		return 1
	case "top":
		return 2
	default:
		return -1
	}
}
