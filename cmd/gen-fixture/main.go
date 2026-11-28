package main

import (
	"encoding/json"
	"os"

	"spatial-audit/internal/spatial"
)

func main() {
	c := spatial.Case{
		Thresholds: spatial.Thresholds{
			MaxAngleDeg: 15, MaxDistErrM: 0.5, MaxSPLErrDB: 2,
			AudibleSPLDB: 0, MinWeight: 1e-4,
		},
		Layouts:  layouts(),
		Expected: expected(),
		Rendered: rendered(),
	}
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile("testdata/case.json", out, 0o644); err != nil {
		panic(err)
	}
}

func layouts() []spatial.Layout {
	return []spatial.Layout{
		{
			Name: "layoutA",
			Speakers: []spatial.Speaker{
				{ID: "A_FL", Pos: spatial.Vec3{X: -2, Y: 0, Z: 2}, Layer: "top", Active: true},
				{ID: "A_FR", Pos: spatial.Vec3{X: 2, Y: 0, Z: 2}, Layer: "top", Active: true},
				{ID: "A_ML", Pos: spatial.Vec3{X: -2, Y: 0, Z: 0}, Layer: "middle", Active: true},
				{ID: "A_MR", Pos: spatial.Vec3{X: 2, Y: 0, Z: 0}, Layer: "middle", Active: true},
				{ID: "A_BL", Pos: spatial.Vec3{X: -2, Y: 0, Z: -2}, Layer: "bottom", Active: true},
				{ID: "A_BR", Pos: spatial.Vec3{X: 2, Y: 0, Z: -2}, Layer: "bottom", Active: true},
			},
		},
		{
			Name: "layoutB",
			Speakers: []spatial.Speaker{
				{ID: "B_TL", Pos: spatial.Vec3{X: -2, Y: 0, Z: -2}, Layer: "top", Active: true},
				{ID: "B_TR", Pos: spatial.Vec3{X: 2, Y: 0, Z: -2}, Layer: "top", Active: true},
				{ID: "B_ML", Pos: spatial.Vec3{X: -2, Y: 0, Z: 0}, Layer: "middle", Active: true},
				{ID: "B_MR", Pos: spatial.Vec3{X: 2, Y: 0, Z: 0}, Layer: "middle", Active: true},
				{ID: "B_BL", Pos: spatial.Vec3{X: -2, Y: 0, Z: 2}, Layer: "bottom", Active: true},
				{ID: "B_BR", Pos: spatial.Vec3{X: 2, Y: 0, Z: 2}, Layer: "bottom", Active: true},
			},
		},
	}
}
