package dash

import "testing"

func TestMatchIdentitiesUsesFingerprintNotID(t *testing.T) {
	oldTL, _ := Normalize([]InputPeriod{
		{ID: "p0", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "same-codec")}},
	}, Config{TimelineTimescale: 90000})

	// Refresh reuses the same manifest id string but changes the codec init,
	// and introduces a genuinely new period carrying the old fingerprint.
	newTL, _ := Normalize([]InputPeriod{
		{ID: "p0", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "new-codec")}},
		{ID: "pX", Order: 1, Start: sec(10), Duration: sec(5), Sets: []AdaptationSet{audioSet(0, "same-codec")}},
	}, Config{TimelineTimescale: 90000})

	ids := MatchIdentities(oldTL, newTL)
	if ids[0].matched {
		t.Fatal("same id but changed fingerprint must not match")
	}
	if !ids[1].matched || ids[1].fromUID != 0 {
		t.Fatalf("fingerprint continuation must match old uid 0: %+v", ids[1])
	}
}

func TestPlanReusesPipelineWithoutRestart(t *testing.T) {
	oldTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "codec")}},
	}, Config{TimelineTimescale: 90000})
	newTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "codec")}},
		{ID: "b", Order: 1, Start: sec(10), Duration: sec(5), Sets: []AdaptationSet{audioSet(0, "codec")}},
	}, Config{TimelineTimescale: 90000})

	plans, err := NewSwitchPlanner(oldTL, Config{TimelineTimescale: 90000}).Plan(newTL)
	if err != nil {
		t.Fatal(err)
	}
	var bp *Plan
	for i := range plans {
		if plans[i].ToUID == 1 {
			bp = &plans[i]
		}
	}
	if bp == nil {
		t.Fatal("missing plan for second period")
	}
	if !bp.Reused {
		t.Fatal("matching fingerprint must reuse the audio pipeline")
	}
	wantOrder := []StepKind{
		StepMatchIdentity, StepFinishOld, StepDrainDecoder, StepHoldClock,
		StepReusePipeline, StepPrimeDecoder, StepPresentFirst,
	}
	assertStepOrder(t, bp.Steps, wantOrder)
}

func TestPlanReinitWhenCodecChanges(t *testing.T) {
	oldTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "old")}},
	}, Config{TimelineTimescale: 90000})
	newTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "old")}},
		{ID: "b", Order: 1, Start: sec(10), Duration: sec(5), Sets: []AdaptationSet{audioSet(0, "new")}},
	}, Config{TimelineTimescale: 90000})

	plans, _ := NewSwitchPlanner(oldTL, Config{TimelineTimescale: 90000}).Plan(newTL)
	bp := plans[1]
	if bp.Reused {
		t.Fatal("changed fingerprint must not reuse the pipeline")
	}
	wantOrder := []StepKind{
		StepMatchIdentity, StepFinishOld, StepDrainDecoder, StepHoldClock,
		StepReinitPipeline, StepPrimeDecoder, StepPresentFirst,
	}
	assertStepOrder(t, bp.Steps, wantOrder)
}

func TestPlanFlushesGapFirst(t *testing.T) {
	oldTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "c")}},
	}, Config{TimelineTimescale: 90000})
	newTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "c")}},
		{ID: "b", Order: 1, Start: sec(6), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "d")}},
	}, Config{TimelineTimescale: 90000})

	plans, _ := NewSwitchPlanner(oldTL, Config{TimelineTimescale: 90000}).Plan(newTL)
	bp := plans[1]
	if bp.Gap == nil || bp.Steps[0].Kind != StepFlushGap {
		t.Fatalf("gap must be flushed before any switch step: %+v", bp.Steps)
	}
}

func TestPlanDeterministicAcrossRuns(t *testing.T) {
	mk := func() Timeline {
		tl, _ := Normalize([]InputPeriod{
			{ID: "p", Order: 0, Start: sec(0), Duration: sec(5), Sets: []AdaptationSet{audioSet(0, "c")}},
			{ID: "q", Order: 1, Start: sec(5), Duration: sec(5), Sets: []AdaptationSet{audioSet(0, "c")}},
		}, Config{TimelineTimescale: 90000})
		return tl
	}
	oldTL := mk()
	first, err := NewSwitchPlanner(oldTL, Config{TimelineTimescale: 90000}).Plan(mk())
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewSwitchPlanner(mk(), Config{TimelineTimescale: 90000}).Plan(mk())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) {
		t.Fatal("plan length differs between runs")
	}
	for i := range first {
		if len(first[i].Steps) != len(second[i].Steps) {
			t.Fatalf("step count differs at plan %d", i)
		}
		for j := range first[i].Steps {
			if first[i].Steps[j].Kind != second[i].Steps[j].Kind {
				t.Fatalf("nondeterministic step at %d.%d", i, j)
			}
		}
	}
}

func TestGapForcesReinitEvenWithSameFingerprint(t *testing.T) {
	// Old and new share one codec fingerprint, but the new timeline has a real
	// gap between them. The clock must discontinue rather than silently reuse.
	oldTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "c")}},
	}, Config{TimelineTimescale: 90000})
	newTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "c")}},
		{ID: "b", Order: 1, Start: sec(9), Duration: sec(3), Sets: []AdaptationSet{audioSet(0, "c")}},
	}, Config{TimelineTimescale: 90000})

	ids := MatchIdentities(oldTL, newTL)
	if ids[1].matched {
		t.Fatalf("period across a gap must not match: %+v", ids[1])
	}

	plans, _ := NewSwitchPlanner(oldTL, Config{TimelineTimescale: 90000}).Plan(newTL)
	if plans[1].Reused {
		t.Fatal("gap boundary must reinitialize, not reuse the pipeline")
	}
}

func TestStepUIDsAreExplicit(t *testing.T) {
	oldTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "c")}},
	}, Config{TimelineTimescale: 90000})
	newTL, _ := Normalize([]InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "c")}},
		{ID: "b", Order: 1, Start: sec(6), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "d")}},
	}, Config{TimelineTimescale: 90000})

	plans, _ := NewSwitchPlanner(oldTL, Config{TimelineTimescale: 90000}).Plan(newTL)
	for _, step := range plans[1].Steps {
		if step.Kind == StepFlushGap {
			if step.FromUID != -1 || step.ToUID != -1 {
				t.Fatalf("gap step must use -1 UIDs: %+v", step)
			}
			continue
		}
		switch step.Kind {
		case StepFinishOld, StepDrainDecoder:
			if step.ToUID != -1 {
				t.Fatalf("%v must not claim a target period: %+v", step.Kind, step)
			}
		case StepReinitPipeline, StepPrimeDecoder, StepPresentFirst:
			if step.FromUID != -1 {
				t.Fatalf("%v must not claim a source period: %+v", step.Kind, step)
			}
		}
	}
}

func assertStepOrder(t *testing.T, steps []Step, want []StepKind) {
	t.Helper()
	if len(steps) != len(want) {
		t.Fatalf("got %d steps want %d: %+v", len(steps), len(want), steps)
	}
	for i, k := range want {
		if steps[i].Kind != k {
			t.Fatalf("step %d = %v want %v (full: %+v)", i, steps[i].Kind, k, steps)
		}
	}
}
