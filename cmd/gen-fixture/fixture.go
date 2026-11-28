package main

import "spatial-audit/internal/spatial"

func expected() []spatial.ExpectedObject {
	return []spatial.ExpectedObject{
		{
			ID: "obj_stable", Target: spatial.Vec3{X: 0, Y: 0, Z: 0},
			SPLDB: 72, RefDist: 2, MinLayer: "middle", Preferred: "middle",
		},
		{
			ID: "obj_front_high", Target: spatial.Vec3{X: 0, Y: 0, Z: 2},
			SPLDB: 75, RefDist: 2, MinLayer: "top", Preferred: "top",
		},
		{
			ID: "obj_center_mid", Target: spatial.Vec3{X: 0, Y: 0, Z: 0},
			SPLDB: 70, RefDist: 2.0, MinLayer: "middle", Preferred: "middle",
		},
		{
			ID: "obj_far_low", Target: spatial.Vec3{X: 0, Y: 0, Z: -2},
			SPLDB: 65, RefDist: 2, MinLayer: "bottom", Preferred: "bottom",
		},
		{
			ID: "obj_quiet", Target: spatial.Vec3{X: -1.5, Y: 0, Z: 1.5},
			SPLDB: 10, RefDist: 2.12, MinLayer: "middle", Preferred: "top",
		},
	}
}

func c(id string, w float64) spatial.Contribution {
	return spatial.Contribution{SpeakerID: id, Weight: w}
}

func rendered() []spatial.RenderedObject {
	return []spatial.RenderedObject{
		{
			ObjectID: "obj_stable", LayoutName: "layoutA", LayerUsed: "middle",
			Contributions: []spatial.Contribution{c("A_ML", .707), c("A_MR", .707)},
			MeasuredSPL:   72,
		},
		{
			ObjectID: "obj_stable", LayoutName: "layoutB", LayerUsed: "middle",
			Contributions: []spatial.Contribution{c("B_ML", .707), c("B_MR", .707)},
			MeasuredSPL:   72,
		},
		{
			ObjectID: "obj_front_high", LayoutName: "layoutA", LayerUsed: "top",
			Contributions: []spatial.Contribution{c("A_FL", .707), c("A_FR", .707)},
			MeasuredSPL:   75,
		},
		{
			ObjectID: "obj_front_high", LayoutName: "layoutB", LayerUsed: "top",
			Contributions: []spatial.Contribution{c("B_TL", .707), c("B_TR", .707)},
			MeasuredSPL:   75,
		},
		{
			ObjectID: "obj_center_mid", LayoutName: "layoutA", LayerUsed: "middle",
			Contributions: []spatial.Contribution{c("A_ML", .707), c("A_MR", .707)},
			MeasuredSPL:   70,
		},
		{
			ObjectID: "obj_center_mid", LayoutName: "layoutB", LayerUsed: "middle",
			Contributions: []spatial.Contribution{c("B_ML", .99), c("B_MR", .15)},
			MeasuredSPL:   70,
		},
		{
			ObjectID: "obj_far_low", LayoutName: "layoutA", LayerUsed: "bottom",
			Contributions: []spatial.Contribution{c("A_BL", .707), c("A_BR", .707)},
			MeasuredSPL:   65,
		},
		{
			ObjectID: "obj_far_low", LayoutName: "layoutB", LayerUsed: "middle",
			Degraded: true, DegradeReason: "bottom speakers offline, folded up",
			Contributions: []spatial.Contribution{c("B_ML", .707), c("B_MR", .707)},
			MeasuredSPL:   60,
		},
		{
			ObjectID: "obj_quiet", LayoutName: "layoutA", LayerUsed: "top",
			Contributions: []spatial.Contribution{c("A_FL", .707), c("A_ML", .707)},
			MeasuredSPL:   10,
		},
		{
			ObjectID: "obj_quiet", LayoutName: "layoutB", LayerUsed: "bottom",
			Degraded: true, DegradeReason: "top layer missing, folded to bottom",
			Contributions: []spatial.Contribution{c("B_BR", .707), c("B_MR", .707)},
			MeasuredSPL:   10,
		},
	}
}
