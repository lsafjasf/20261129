package acoustics

import (
	"fmt"
	"math"
)

// Position is a Cartesian point in metres.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// DistanceTo returns the Euclidean distance between two positions.
func (p Position) DistanceTo(other Position) float64 {
	dx, dy, dz := p.X-other.X, p.Y-other.Y, p.Z-other.Z
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

// Waypoint pins the source position at a listener-independent time.
type Waypoint struct {
	TimeSec  float64  `json:"time_sec"`
	Position Position `json:"position"`
}

// Trajectory is a time-ordered, linearly interpolated source path.
type Trajectory []Waypoint

// Validate rejects unsorted or degenerate trajectories.
func (tr Trajectory) Validate() error {
	if len(tr) == 0 {
		return fmt.Errorf("trajectory must contain at least one waypoint")
	}
	for i, wp := range tr {
		if math.IsNaN(wp.TimeSec) || math.IsInf(wp.TimeSec, 0) {
			return fmt.Errorf("waypoint %d has invalid time %v", i, wp.TimeSec)
		}
		if i > 0 && wp.TimeSec <= tr[i-1].TimeSec {
			return fmt.Errorf("waypoint times must strictly increase at index %d", i)
		}
	}
	return nil
}

// PositionAt returns the interpolated position at t. Times outside the
// trajectory are clamped to the nearest endpoint.
func (tr Trajectory) PositionAt(t float64) Position {
	if t <= tr[0].TimeSec {
		return tr[0].Position
	}
	last := len(tr) - 1
	if t >= tr[last].TimeSec {
		return tr[last].Position
	}
	for i := 1; i <= last; i++ {
		if t <= tr[i].TimeSec {
			a, b := tr[i-1], tr[i]
			u := (t - a.TimeSec) / (b.TimeSec - a.TimeSec)
			return Position{
				X: a.Position.X + u*(b.Position.X-a.Position.X),
				Y: a.Position.Y + u*(b.Position.Y-a.Position.Y),
				Z: a.Position.Z + u*(b.Position.Z-a.Position.Z),
			}
		}
	}
	return tr[last].Position
}

// DistancePressureGain returns free-field spherical spreading:
// p(r) / p(rRef) = rRef / r. The near field is clamped at rRef.
func DistancePressureGain(distanceM, referenceDistanceM float64) float64 {
	if referenceDistanceM <= 0 {
		return 0
	}
	effectiveDistance := math.Max(distanceM, referenceDistanceM)
	return referenceDistanceM / effectiveDistance
}

// DistanceAttenuationDB converts a pressure gain to a level reduction.
func DistanceAttenuationDB(distanceM, referenceDistanceM float64) float64 {
	gain := DistancePressureGain(distanceM, referenceDistanceM)
	if gain <= 0 {
		return math.Inf(-1)
	}
	return 20 * math.Log10(gain)
}
