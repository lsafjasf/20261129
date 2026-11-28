package headtrack

import "math"

// Pose is a head orientation in radians.
type Pose struct {
	Yaw   float64 // rotation about the vertical axis, wraps at ±pi
	Pitch float64
	Roll  float64
}

const twoPi = 2 * math.Pi

// wrapAngle normalizes an angle to [-pi, pi).
func wrapAngle(a float64) float64 {
	a = math.Mod(a+math.Pi, twoPi)
	if a < 0 {
		a += twoPi
	}
	return a - math.Pi
}

// delta returns the shortest per-axis angular difference b-a.
func delta(a, b Pose) Pose {
	return Pose{
		Yaw:   wrapAngle(b.Yaw - a.Yaw),
		Pitch: wrapAngle(b.Pitch - a.Pitch),
		Roll:  wrapAngle(b.Roll - a.Roll),
	}
}

// add returns p+d with every axis wrapped.
func add(p, d Pose) Pose {
	return Pose{
		Yaw:   wrapAngle(p.Yaw + d.Yaw),
		Pitch: wrapAngle(p.Pitch + d.Pitch),
		Roll:  wrapAngle(p.Roll + d.Roll),
	}
}

func scale(p Pose, k float64) Pose {
	return Pose{Yaw: p.Yaw * k, Pitch: p.Pitch * k, Roll: p.Roll * k}
}

// lerp interpolates from a to b along the shortest angular path.
func lerp(a, b Pose, t float64) Pose {
	return add(a, scale(delta(a, b), t))
}

// angularDist is the combined rotation magnitude between two poses.
func angularDist(a, b Pose) float64 {
	d := delta(a, b)
	return math.Sqrt(d.Yaw*d.Yaw + d.Pitch*d.Pitch + d.Roll*d.Roll)
}

// almostEqual reports whether two poses differ by at most eps radians.
func almostEqual(a, b Pose, eps float64) bool {
	return angularDist(a, b) <= eps
}

// speed is the total angular speed of a per-axis velocity, in rad/s.
func speed(v Pose) float64 {
	return math.Sqrt(v.Yaw*v.Yaw + v.Pitch*v.Pitch + v.Roll*v.Roll)
}

// Degrees converts radians to degrees, for logging and display.
func Degrees(rad float64) float64 { return rad * 180 / math.Pi }

// Radians converts degrees to radians.
func Radians(deg float64) float64 { return deg * math.Pi / 180 }
