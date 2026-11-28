package spatial

import (
	"math"
	"testing"
)

func TestAngleDeg(t *testing.T) {
	cases := []struct {
		name string
		a, b Vec3
		want float64
	}{
		{"aligned", Vec3{0, 0, 1}, Vec3{0, 0, 2}, 0},
		{"opposite", Vec3{0, 0, 1}, Vec3{0, 0, -1}, 180},
		{"right angle", Vec3{1, 0, 0}, Vec3{0, 0, 1}, 90},
		{"zero vector", Vec3{}, Vec3{0, 0, 1}, 180},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := angleDeg(tc.a, tc.b); math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("angleDeg = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPhantomPositionEnergyWeighted(t *testing.T) {
	speakers := map[string]Speaker{
		"L": {ID: "L", Pos: Vec3{-2, 0, 0}, Active: true},
		"R": {ID: "R", Pos: Vec3{2, 0, 0}, Active: true},
	}
	ro := RenderedObject{
		Contributions: []Contribution{
			{SpeakerID: "L", Weight: 0.707},
			{SpeakerID: "R", Weight: 0.707},
		},
	}
	pos, energy := PhantomPosition(ro, speakers, 1e-4)
	if math.Abs(pos.X) > 1e-9 || pos.Y != 0 || pos.Z != 0 {
		t.Fatalf("phantom not centered at origin: %+v", pos)
	}
	if energy <= 0 {
		t.Fatalf("energy should be positive, got %v", energy)
	}
}

func TestPhantomPositionIgnoresInactiveAndQuiet(t *testing.T) {
	speakers := map[string]Speaker{
		"L": {ID: "L", Pos: Vec3{-2, 0, 0}, Active: true},
		"R": {ID: "R", Pos: Vec3{2, 0, 0}, Active: false},
	}
	ro := RenderedObject{
		Contributions: []Contribution{
			{SpeakerID: "L", Weight: 0.9},
			{SpeakerID: "R", Weight: 0.9},
			{SpeakerID: "G", Weight: 0.9},
		},
	}
	pos, energy := PhantomPosition(ro, speakers, 1e-4)
	if pos.X != -2 || energy == 0 {
		t.Fatalf("only the active speaker should contribute, got %+v energy=%v", pos, energy)
	}
}

func TestLayerRankOrdering(t *testing.T) {
	if !(layerRank("bottom") < layerRank("middle") &&
		layerRank("middle") < layerRank("top")) {
		t.Fatal("layer ranks must order bottom < middle < top")
	}
	if layerRank("unknown") != -1 {
		t.Fatal("unknown layer must rank as -1")
	}
}
