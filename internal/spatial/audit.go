package spatial

import (
	"fmt"
	"math"
	"sort"
)

// CheckResult holds every per-object, per-layout verdict.
type CheckResult struct {
	ObjectID   string `json:"objectId"`
	LayoutName string `json:"layoutName"`

	AngleDeg  float64 `json:"angleDeg"`
	AnglePass bool    `json:"anglePass"`
	DistErrM  float64 `json:"distErrM"`
	DistPass  bool    `json:"distPass"`
	SPLErrDB  float64 `json:"splErrDb"`
	SPLPass   bool    `json:"splPass"`
	LayerPass bool    `json:"layerPass"`
	LayerNote string  `json:"layerNote,omitempty"`

	// Audible means the object produces enough SPL to be heard.
	Audible bool `json:"audible"`
	// Landed means the phantom position matches the authored target
	// within the angle and distance tolerances.
	Landed bool `json:"landed"`
	// Pass is the strict per-object acceptance: every dimension holds.
	Pass bool `json:"pass"`

	// Phantom is the reconstructed perceived position.
	Phantom Vec3 `json:"phantom"`
	// Energy is the summed panning energy used for reconstruction.
	Energy float64 `json:"energy"`
}

// ObjectReport groups the layout-specific results for one object and
// flags divergent mappings between layouts.
type ObjectReport struct {
	ObjectID string        `json:"objectId"`
	Checks   []CheckResult `json:"checks"`
	// Divergent is true when two layouts place the object farther apart
	// than the distance tolerance, i.e. two different coordinate maps.
	Divergent bool    `json:"divergent"`
	MaxSpread float64 `json:"maxSpreadM"`
	Pass      bool    `json:"pass"`
}

// Report is the full acceptance output.
type Report struct {
	Objects      []ObjectReport `json:"objects"`
	Passed       int            `json:"passedObjects"`
	Failed       int            `json:"failedObjects"`
	LoudnessOnly bool           `json:"loudnessOnlyPassed"`
	StrictPass   bool           `json:"strictPass"`
}

// Audit runs the full per-object acceptance suite.
func Audit(c Case) (Report, error) {
	c.Thresholds.withDefaults()

	layouts := map[string]Layout{}
	for _, l := range c.Layouts {
		layouts[l.Name] = l
	}

	expected := map[string]ExpectedObject{}
	for _, e := range c.Expected {
		expected[e.ID] = e
	}

	byObject := map[string][]RenderedObject{}
	for _, ro := range c.Rendered {
		if _, ok := expected[ro.ObjectID]; !ok {
			return Report{}, fmt.Errorf("rendered object %q has no expected entry", ro.ObjectID)
		}
		if _, ok := layouts[ro.LayoutName]; !ok {
			return Report{}, fmt.Errorf("rendered object %q references unknown layout %q", ro.ObjectID, ro.LayoutName)
		}
		byObject[ro.ObjectID] = append(byObject[ro.ObjectID], ro)
	}

	rep := Report{}
	for _, exp := range c.Expected {
		renders := byObject[exp.ID]
		if len(renders) == 0 {
			return Report{}, fmt.Errorf("object %q has no rendered output", exp.ID)
		}
		objRep, err := auditObject(exp, renders, layouts, c.Thresholds)
		if err != nil {
			return Report{}, err
		}
		rep.Objects = append(rep.Objects, objRep)
	}

	sort.Slice(rep.Objects, func(i, j int) bool {
		return rep.Objects[i].ObjectID < rep.Objects[j].ObjectID
	})

	rep.LoudnessOnly = loudnessOnlyPasses(c)
	for _, o := range rep.Objects {
		if o.Pass {
			rep.Passed++
		} else {
			rep.Failed++
		}
	}
	rep.StrictPass = rep.Failed == 0
	return rep, nil
}

func auditObject(exp ExpectedObject, renders []RenderedObject, layouts map[string]Layout, th Thresholds) (ObjectReport, error) {
	rep := ObjectReport{ObjectID: exp.ID}

	for _, ro := range renders {
		layout := layouts[ro.LayoutName]
		speakers := map[string]Speaker{}
		for _, sp := range layout.Speakers {
			speakers[sp.ID] = sp
		}

		phantom, energy := PhantomPosition(ro, speakers, th.MinWeight)
		check := CheckResult{
			ObjectID:   exp.ID,
			LayoutName: ro.LayoutName,
			Phantom:    phantom,
			Energy:     energy,
		}

		// Distance: radial distance from the listening position.
		targetDist := norm(exp.Target)
		renderedDist := norm(phantom)
		check.DistErrM = math.Abs(renderedDist - targetDist)
		check.DistPass = check.DistErrM <= th.MaxDistErrM

		// Direction: angle between target and rendered phantom direction.
		// A target at the listening position has no direction; it passes
		// only when the phantom is also at the origin.
		switch {
		case targetDist < 1e-9 && renderedDist < 1e-9:
			check.AngleDeg = 0
			check.AnglePass = true
		case targetDist < 1e-9:
			check.AngleDeg = 180
			check.AnglePass = false
		default:
			check.AngleDeg = angleDeg(exp.Target, phantom)
			check.AnglePass = check.AngleDeg <= th.MaxAngleDeg
		}

		// Sound pressure: compare measured SPL against the expected SPL
		// adjusted for the rendered distance (inverse-square falloff).
		// A phantom at the listening position is evaluated at the
		// reference distance to avoid a divergent gain term.
		effectiveDist := renderedDist
		if effectiveDist < 1e-9 {
			effectiveDist = exp.RefDist
		}
		distanceGainDB := 0.0
		if exp.RefDist > 0 && effectiveDist > 0 {
			distanceGainDB = 20 * math.Log10(exp.RefDist/effectiveDist)
		}
		expectedSPL := exp.SPLDB + distanceGainDB
		check.SPLErrDB = math.Abs(ro.MeasuredSPL - expectedSPL)
		check.SPLPass = check.SPLErrDB <= th.MaxSPLErrDB

		// Layer degradation: a missing top-layer speaker may force a
		// downward fold. It is acceptable only if it stays at or above
		// the authored minimum layer.
		check.LayerPass, check.LayerNote = checkLayer(exp, ro)

		// Separate audibility from positional landing.
		check.Audible = ro.MeasuredSPL >= th.AudibleSPLDB && energy > 0
		check.Landed = check.AnglePass && check.DistPass
		check.Pass = check.Audible && check.Landed && check.SPLPass && check.LayerPass

		rep.Checks = append(rep.Checks, check)
	}

	sort.Slice(rep.Checks, func(i, j int) bool {
		return rep.Checks[i].LayoutName < rep.Checks[j].LayoutName
	})

	rep.MaxSpread = maxPhantomSpread(rep.Checks)
	rep.Divergent = rep.MaxSpread > th.MaxDistErrM
	rep.Pass = !rep.Divergent
	for _, c := range rep.Checks {
		if !c.Pass {
			rep.Pass = false
		}
	}
	return rep, nil
}

func checkLayer(exp ExpectedObject, ro RenderedObject) (bool, string) {
	want := layerRank(exp.MinLayer)
	got := layerRank(ro.LayerUsed)
	if want < 0 {
		return true, "no minimum layer authored"
	}
	if got < 0 {
		return false, fmt.Sprintf("unknown rendered layer %q", ro.LayerUsed)
	}
	if got < want {
		return false, fmt.Sprintf("degraded below minimum: %s -> %s (%s)",
			exp.Preferred, ro.LayerUsed, ro.DegradeReason)
	}
	if ro.Degraded {
		return true, fmt.Sprintf("degraded but within minimum: %s (%s)",
			ro.LayerUsed, ro.DegradeReason)
	}
	return true, ro.LayerUsed
}

func maxPhantomSpread(checks []CheckResult) float64 {
	var max float64
	for i := 0; i < len(checks); i++ {
		for j := i + 1; j < len(checks); j++ {
			if d := dist(checks[i].Phantom, checks[j].Phantom); d > max {
				max = d
			}
		}
	}
	return max
}

// loudnessOnlyPasses reproduces the legacy acceptance rule: sum every
// object's energy into one total loudness number and compare that only.
// It deliberately discards position and layer information, which is why
// two divergent coordinate maps can both pass.
func loudnessOnlyPasses(c Case) bool {
	tol := c.Thresholds.MaxSPLErrDB
	if tol == 0 {
		tol = DefaultThresholds().MaxSPLErrDB
	}

	expected := map[string]ExpectedObject{}
	var refEnergy float64
	for _, e := range c.Expected {
		expected[e.ID] = e
		refEnergy += math.Pow(10, e.SPLDB/10)
	}

	// Aggregate per layout: each coordinate map is accepted on its own
	// total loudness, which is exactly why a divergent map slips through.
	gotByLayout := map[string]float64{}
	for _, ro := range c.Rendered {
		if _, ok := expected[ro.ObjectID]; !ok {
			continue
		}
		gotByLayout[ro.LayoutName] += math.Pow(10, ro.MeasuredSPL/10)
	}

	refTotal := c.ReferenceTotalSPLDB
	if refTotal == 0 {
		refTotal = 10 * math.Log10(refEnergy)
	}
	for _, gotEnergy := range gotByLayout {
		gotTotal := 10 * math.Log10(gotEnergy)
		if math.Abs(gotTotal-refTotal) > tol {
			return false
		}
	}
	return true
}
