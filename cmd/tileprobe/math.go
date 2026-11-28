package main

import "math"

func tanDegrees(degrees float64) float64 {
	return math.Tan(degrees * math.Pi / 180)
}

func atanDegrees(value float64) float64 {
	return math.Atan(value) * 180 / math.Pi
}
