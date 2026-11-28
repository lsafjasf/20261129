package sceneaudio

import (
	"errors"
	"fmt"
	"math"
	"time"
)

const speedOfSound = 343.0

type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func (v Vec3) Add(other Vec3) Vec3 {
	return Vec3{X: v.X + other.X, Y: v.Y + other.Y, Z: v.Z + other.Z}
}

func (v Vec3) Sub(other Vec3) Vec3 {
	return Vec3{X: v.X - other.X, Y: v.Y - other.Y, Z: v.Z - other.Z}
}

func (v Vec3) Scale(factor float64) Vec3 {
	return Vec3{X: v.X * factor, Y: v.Y * factor, Z: v.Z * factor}
}

func (v Vec3) Dot(other Vec3) float64 {
	return v.X*other.X + v.Y*other.Y + v.Z*other.Z
}

func (v Vec3) Length() float64 {
	return math.Sqrt(v.Dot(v))
}

func (v Vec3) Distance(other Vec3) float64 {
	return v.Sub(other).Length()
}

func (v Vec3) Normalized() Vec3 {
	length := v.Length()
	if length < 1e-12 {
		return Vec3{}
	}
	return v.Scale(1 / length)
}

func (v Vec3) Lerp(other Vec3, t float64) Vec3 {
	return v.Add(other.Sub(v).Scale(t))
}

func (v Vec3) Equal(other Vec3, epsilon float64) bool {
	return math.Abs(v.X-other.X) <= epsilon &&
		math.Abs(v.Y-other.Y) <= epsilon &&
		math.Abs(v.Z-other.Z) <= epsilon
}

// RoomResponse describes the audible response of one scene. ResponseLength is
// the time for the diffuse tail to decay by 60 dB (RT60). EarlyReflectionDelay
// is measured from the start of the wet signal, not from the direct sound.
type RoomResponse struct {
	Name                 string        `json:"name"`
	ResponseLength       time.Duration `json:"responseLength"`
	EarlyReflectionDelay time.Duration `json:"earlyReflectionDelay"`
	PreDelay             time.Duration `json:"preDelay"`
	DirectGain           float64       `json:"directGain"`
	EarlyGain            float64       `json:"earlyGain"`
	TailGain             float64       `json:"tailGain"`
	SourcePosition       Vec3          `json:"sourcePosition"`
	ListenerPosition     Vec3          `json:"listenerPosition"`
}

func (r RoomResponse) validate() error {
	if r.Name == "" {
		return errors.New("room name is required")
	}
	if r.ResponseLength <= 0 {
		return fmt.Errorf("room %q: response length must be positive", r.Name)
	}
	if r.EarlyReflectionDelay < 0 {
		return fmt.Errorf("room %q: early reflection delay cannot be negative", r.Name)
	}
	if r.PreDelay < 0 {
		return fmt.Errorf("room %q: pre-delay cannot be negative", r.Name)
	}
	if r.DirectGain < 0 || r.EarlyGain < 0 || r.TailGain < 0 {
		return fmt.Errorf("room %q: gains cannot be negative", r.Name)
	}
	if !finite(r.SourcePosition) || !finite(r.ListenerPosition) {
		return fmt.Errorf("room %q: positions must contain finite values", r.Name)
	}
	return nil
}

func (r RoomResponse) normalized() RoomResponse {
	if r.DirectGain == 0 && r.EarlyGain == 0 && r.TailGain == 0 {
		r.DirectGain = 1
		r.EarlyGain = 0.35
		r.TailGain = 0.2
	}
	return r
}

func (r RoomResponse) directPathDelay() time.Duration {
	distance := r.SourcePosition.Distance(r.ListenerPosition)
	return secondsToDuration(distance / speedOfSound)
}

func (r RoomResponse) firstWetArrival(preDelay time.Duration) time.Duration {
	return preDelay + r.EarlyReflectionDelay
}

func finite(v Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

func secondsToDuration(seconds float64) time.Duration {
	if seconds <= 0 {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

func clampDuration(value, low, high time.Duration) time.Duration {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func clampFloat(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
