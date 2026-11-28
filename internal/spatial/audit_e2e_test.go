package spatial

import "testing"

func buildCase() Case {
	return Case{
		Thresholds: DefaultThresholds(),
		Layouts: []Layout{
			{
				Name: "L1",
				Speakers: []Speaker{
					{ID: "l", Pos: Vec3{-1, 0, 0}, Layer: "middle", Active: true},
					{ID: "r", Pos: Vec3{1, 0, 0}, Layer: "middle", Active: true},
					{ID: "t", Pos: Vec3{0, 0, 1}, Layer: "top", Active: true},
				},
			},
			{
				Name: "L2",
				Speakers: []Speaker{
					{ID: "l", Pos: Vec3{0, 0, -1}, Layer: "middle", Active: true},
					{ID: "r", Pos: Vec3{0, 0, 1}, Layer: "middle", Active: true},
				},
			},
		},
		Expected: []ExpectedObject{
			{ID: "good", Target: Vec3{0, 0, 0}, SPLDB: 70, RefDist: 1, MinLayer: "middle"},
			{ID: "remap", Target: Vec3{0, 0, 1}, SPLDB: 70, RefDist: 1, MinLayer: "top", Preferred: "top"},
		},
		Rendered: []RenderedObject{
			{
				ObjectID: "good", LayoutName: "L1", LayerUsed: "middle",
				Contributions: []Contribution{{"l", .707}, {"r", .707}},
				MeasuredSPL:   70,
			},
			{
				ObjectID: "good", LayoutName: "L2", LayerUsed: "middle",
				Contributions: []Contribution{{"l", .707}, {"r", .707}},
				MeasuredSPL:   70,
			},
			{
				ObjectID: "remap", LayoutName: "L1", LayerUsed: "top",
				Contributions: []Contribution{{"t", 1}},
				MeasuredSPL:   70,
			},
			{
				ObjectID: "remap", LayoutName: "L2", LayerUsed: "middle",
				Degraded: true, DegradeReason: "top missing",
				Contributions: []Contribution{{"l", .707}, {"r", .707}},
				MeasuredSPL:   70,
			},
		},
	}
}

func findCheck(t *testing.T, rep ObjectReport, layout string) CheckResult {
	t.Helper()
	for _, c := range rep.Checks {
		if c.LayoutName == layout {
			return c
		}
	}
	t.Fatalf("layout %s not found in report", layout)
	return CheckResult{}
}

func findObject(t *testing.T, r Report, id string) ObjectReport {
	t.Helper()
	for _, o := range r.Objects {
		if o.ObjectID == id {
			return o
		}
	}
	t.Fatalf("object %s not found", id)
	return ObjectReport{}
}

func TestAuditDistinguishesLoudnessFromLanding(t *testing.T) {
	r, err := Audit(buildCase())
	if err != nil {
		t.Fatalf("audit error: %v", err)
	}

	if !r.LoudnessOnly {
		t.Fatal("legacy loudness-only rule must still pass")
	}
	if r.StrictPass {
		t.Fatal("strict rule must fail due to divergent mapping")
	}

	good := findObject(t, r, "good")
	if !good.Pass || good.Divergent {
		t.Fatal("correctly mapped object must pass and not diverge")
	}

	remap := findObject(t, r, "remap")
	if !remap.Divergent {
		t.Fatal("object mapped to different coordinates must diverge")
	}

	l1 := findCheck(t, remap, "L1")
	if !l1.Audible || !l1.Landed || !l1.Pass {
		t.Fatalf("L1 render should be audible and landed: %+v", l1)
	}

	l2 := findCheck(t, remap, "L2")
	// The fold keeps SPL identical, so it is still audible, but it no
	// longer lands at the authored top-layer target and degrades below
	// the minimum layer.
	if !l2.Audible {
		t.Fatal("folded object remains audible at the same SPL")
	}
	if l2.Landed {
		t.Fatal("folded object must not count as landed at target")
	}
	if l2.LayerPass {
		t.Fatal("fold below minimum layer must fail the layer check")
	}
	if l2.Pass {
		t.Fatal("audible-but-misplaced object must not pass strict audit")
	}
}

func TestAuditRejectsInaudibleObject(t *testing.T) {
	c := buildCase()
	c.Thresholds.AudibleSPLDB = 80
	r, err := Audit(c)
	if err != nil {
		t.Fatalf("audit error: %v", err)
	}
	for _, o := range r.Objects {
		for _, ck := range o.Checks {
			if ck.Audible {
				t.Fatalf("object %s/%s should be inaudible below 80 dB", o.ObjectID, ck.LayoutName)
			}
			if ck.Pass {
				t.Fatalf("inaudible object %s/%s cannot pass", o.ObjectID, ck.LayoutName)
			}
		}
	}
}

func TestAuditErrorsOnMissingRender(t *testing.T) {
	c := buildCase()
	c.Rendered = c.Rendered[:2]
	if _, err := Audit(c); err == nil {
		t.Fatal("expected error when an object has no rendered output")
	}
}
