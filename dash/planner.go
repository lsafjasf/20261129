package dash

// SwitchPlanner turns a refreshed timeline into the ordered sequence of
// actions required to reach it without restarting reusable pipelines.
type SwitchPlanner struct {
	old Timeline
	cfg Config
}

// NewSwitchPlanner binds a planner to the timeline currently being played.
func NewSwitchPlanner(old Timeline, cfg Config) *SwitchPlanner {
	return &SwitchPlanner{old: old, cfg: cfg}
}

// Plan computes every boundary transition required to enter newTL. The output
// is fully deterministic: it depends only on the two timelines and the config,
// never on map iteration, manifest ids, or wall-clock timing.
func (sp *SwitchPlanner) Plan(newTL Timeline) ([]Plan, error) {
	normalized, err := Normalize(
		periodsToInputs(newTL),
		sp.cfg,
	)
	if err != nil {
		// Duplicate ids are reported but normalization still succeeds; any
		// other error means the new manifest is unplayable.
		if !IsDuplicateIDError(err) {
			return nil, err
		}
	}
	identities := MatchIdentities(sp.old, normalized)

	var plans []Plan
	for i := range normalized.Periods {
		np := &normalized.Periods[i]
		if np.Kind == PeriodContained {
			continue
		}
		id := identities[np.UID]
		plan := sp.planPeriod(normalized, np, id)
		plans = append(plans, plan)
	}
	return plans, nil
}

func (sp *SwitchPlanner) planPeriod(tl Timeline, np *Period, id identity) Plan {
	from := -1
	if id.matched {
		from = id.fromUID
	}
	plan := Plan{
		At:      np.Start,
		ToUID:   np.UID,
		FromUID: from,
		Reused:  id.matched,
		Reason:  id.reason,
	}

	// A gap before this period is flushed first, using an explicit
	// discontinuity instead of fabricated timestamps.
	for _, g := range tl.Gaps {
		if g.To.Cmp(np.Start) == 0 {
			gap := g
			plan.Gap = &gap
			plan.Steps = append(plan.Steps, Step{
				Kind: StepFlushGap, At: g.From, FromUID: -1, ToUID: -1,
				Detail: "advance clock over uncovered interval",
			})
			break
		}
	}

	if id.matched {
		plan.Steps = append(plan.Steps,
			Step{Kind: StepMatchIdentity, FromUID: from, ToUID: np.UID, At: np.Start, Reused: true, Detail: id.reason},
			Step{Kind: StepFinishOld, FromUID: from, ToUID: -1, At: np.Start, Detail: "drain buffered outgoing samples"},
			Step{Kind: StepDrainDecoder, FromUID: from, ToUID: -1, At: np.Start, Detail: "render up to boundary sample"},
			Step{Kind: StepHoldClock, FromUID: from, ToUID: np.UID, At: np.Start, Reused: true, Detail: "keep shared presentation clock"},
			Step{Kind: StepReusePipeline, FromUID: from, ToUID: np.UID, At: np.Start, Reused: true, Detail: "same codec init, no audio restart"},
			Step{Kind: StepPrimeDecoder, FromUID: -1, ToUID: np.UID, At: np.Start, Reused: true, Detail: "queue first new-period samples"},
			Step{Kind: StepPresentFirst, FromUID: -1, ToUID: np.UID, At: np.Start, Reused: true, Detail: "render first sample at boundary"},
		)
		return plan
	}

	plan.Steps = append(plan.Steps,
		Step{Kind: StepMatchIdentity, FromUID: from, ToUID: np.UID, At: np.Start, Detail: id.reason},
		Step{Kind: StepFinishOld, FromUID: from, ToUID: -1, At: np.Start, Detail: "drain buffered outgoing samples"},
		Step{Kind: StepDrainDecoder, FromUID: from, ToUID: -1, At: np.Start, Detail: "render up to boundary sample"},
		Step{Kind: StepHoldClock, FromUID: from, ToUID: np.UID, At: np.Start, Detail: "keep shared presentation clock"},
		Step{Kind: StepReinitPipeline, FromUID: -1, ToUID: np.UID, At: np.Start, Detail: "load init segment and reset decoder"},
		Step{Kind: StepPrimeDecoder, FromUID: -1, ToUID: np.UID, At: np.Start, Detail: "decode first new-period samples in advance"},
		Step{Kind: StepPresentFirst, FromUID: -1, ToUID: np.UID, At: np.Start, Detail: "render first sample at boundary"},
	)
	return plan
}

// periodsToInputs re-wraps an already normalized timeline so re-normalization
// inside Plan applies identical overlap/id rules to refreshed manifests.
func periodsToInputs(tl Timeline) []InputPeriod {
	in := make([]InputPeriod, 0, len(tl.Periods))
	for _, p := range tl.Periods {
		in = append(in, InputPeriod{
			ID:       p.ManifestID,
			Order:    p.Order,
			Start:    p.Start,
			Duration: p.Duration,
			Kind:     p.Kind,
			Sets:     p.Sets,
		})
	}
	return in
}
