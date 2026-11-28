package main

import (
	"fmt"

	"dashperiods/dash"
)

func sec(v int64) dash.Rat { return dash.NewRat(v, 1) }

func audio(pto int64, fp string) dash.AdaptationSet {
	return dash.AdaptationSet{
		ContentType: "audio",
		Role:        "main",
		Lang:        "en",
		Timescale:   48000,
		PTO:         dash.NewRat(pto, 48000),
		Fingerprint: fp,
	}
}

func main() {
	cfg := dash.Config{Overlap: dash.OverlapPreferNewer, TimelineTimescale: 90000}

	// Manifest #1: periods "a" and "b" overlap on the presentation timeline.
	first := []dash.InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10), Sets: []dash.AdaptationSet{audio(1000, "aac-x")}},
		{ID: "b", Order: 1, Start: sec(8), Duration: sec(6), Sets: []dash.AdaptationSet{audio(500, "aac-x")}},
	}
	tl, err := dash.Normalize(first, cfg)
	fmt.Println("== normalize: overlap + inferred identities ==")
	if err != nil {
		fmt.Printf("reported (non-fatal): %v\n", err)
	}
	printTimeline(tl)

	// Manifest #2 keeps the same codec but introduces a gap and reuses an id.
	refreshed := []dash.InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(8), Sets: []dash.AdaptationSet{audio(1000, "aac-x")}},
		{ID: "a", Order: 1, Start: sec(12), Duration: sec(4), Sets: []dash.AdaptationSet{audio(0, "aac-x")}},
		{ID: "c", Order: 2, Start: sec(16), Duration: sec(4), Sets: []dash.AdaptationSet{audio(0, "aac-y")}},
	}
	newTL, err := dash.Normalize(refreshed, cfg)
	fmt.Println("\n== refreshed manifest: duplicate id + gap + codec change ==")
	if err != nil {
		fmt.Printf("reported (non-fatal): %v\n", err)
	}
	printTimeline(newTL)

	fmt.Println("\n== presentation / period / media mapping ==")
	m := dash.NewMapping(newTL)
	for _, t := range []int64{2, 12, 16, 17} {
		p, _, media, mErr := m.PresentationToMedia(sec(t), "audio", "main", "en")
		if mErr != nil {
			fmt.Printf("t=%2ds -> %v\n", t, mErr)
			continue
		}
		back, _ := m.MediaToPresentation(p.UID, "audio", "main", "en", media)
		fmt.Printf("t=%2ds periodUID=%d media=%v (%.4fs) roundTrip=%.3fs\n",
			t, p.UID, media, media.Seconds(), back.Seconds())
	}

	fmt.Println("\n== deterministic switch sequence ==")
	plans, pErr := dash.NewSwitchPlanner(tl, cfg).Plan(newTL)
	if pErr != nil {
		panic(pErr)
	}
	for _, plan := range plans {
		mode := "reinit"
		if plan.Reused {
			mode = "reuse (no audio restart)"
		}
		fmt.Printf("boundary at %.0fs -> period UID %d [%s] reason=%q\n",
			plan.At.Seconds(), plan.ToUID, mode, plan.Reason)
		if plan.Gap != nil {
			fmt.Printf("  gap %.0fs..%.0fs flushed as discontinuity\n",
				plan.Gap.From.Seconds(), plan.Gap.To.Seconds())
		}
		for i, step := range plan.Steps {
			fmt.Printf("  %d. %-18s at %5.1fs from=%d to=%d\n",
				i+1, stepName(step.Kind), step.At.Seconds(), step.FromUID, step.ToUID)
		}
	}
}

func printTimeline(tl dash.Timeline) {
	for _, p := range tl.Periods {
		fmt.Printf("uid=%d id=%q start=%4.1fs dur=%5.2fs end=%5.2fs kind=%s trimmed=%.2fs\n",
			p.UID, p.ManifestID, p.Start.Seconds(), p.Duration.Seconds(),
			p.End().Seconds(), kindName(p.Kind), p.Trimmed.Seconds())
	}
	for _, g := range tl.Gaps {
		fmt.Printf("GAP %.1fs..%.1fs\n", g.From.Seconds(), g.To.Seconds())
	}
}

func kindName(k dash.PeriodKind) string {
	switch k {
	case dash.PeriodEarlyTerminated:
		return "early-terminated"
	case dash.PeriodContained:
		return "contained"
	default:
		return "normal"
	}
}

func stepName(k dash.StepKind) string {
	names := [...]string{
		"FlushGap", "FinishOld", "DrainDecoder", "HoldClock",
		"MatchIdentity", "ReusePipeline", "ReinitPipeline",
		"PrimeDecoder", "PresentFirst",
	}
	if int(k) < 0 || int(k) >= len(names) {
		return "Unknown"
	}
	return names[k]
}
