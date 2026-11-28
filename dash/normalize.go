package dash

import (
	"errors"
	"fmt"
	"sort"
)

// DuplicateIDError reports a Period@id reused within one MPD. The normalizer
// still completes (identity must never depend on the id), but callers should
// surface this because string-based switch logic would misbehave.
type DuplicateIDError struct {
	ID    string
	Count int
}

func (e *DuplicateIDError) Error() string {
	return fmt.Sprintf("dash: duplicate Period id %q appears %d times", e.ID, e.Count)
}

// Normalize turns raw parsed periods into a deterministic timeline.
//
// Ordering rule (fixed, not configuration): sort by Start ascending, then by
// document Order ascending, then by ManifestID lexicographically. Manifest
// order therefore decides ties but never reorders distinct starts.
func Normalize(in []InputPeriod, cfg Config) (Timeline, error) {
	if cfg.TimelineTimescale <= 0 {
		return Timeline{}, errors.New("dash: TimelineTimescale must be positive")
	}
	ts := cfg.TimelineTimescale

	periods := make([]InputPeriod, len(in))
	copy(periods, in)
	sort.SliceStable(periods, func(i, j int) bool {
		if c := periods[i].Start.Cmp(periods[j].Start); c != 0 {
			return c < 0
		}
		if periods[i].Order != periods[j].Order {
			return periods[i].Order < periods[j].Order
		}
		return periods[i].ID < periods[j].ID
	})

	if err := inferDurations(periods); err != nil {
		return Timeline{}, err
	}

	out := make([]Period, 0, len(periods))
	seenIDs := map[string]int{}
	var dupErrs []error
	for uid, ip := range periods {
		seenIDs[ip.ID]++
		p := Period{
			UID:        uid,
			ManifestID: ip.ID,
			Order:      ip.Order,
			Kind:       ip.Kind,
			Start:      ip.Start.AsRat(ts),
			Duration:   ip.Duration.AsRat(ts),
			Sets:       append([]AdaptationSet(nil), ip.Sets...),
		}
		out = append(out, p)
	}
	for id, n := range seenIDs {
		if n > 1 {
			dupErrs = append(dupErrs, &DuplicateIDError{ID: id, Count: n})
		}
	}

	resolveOverlaps(out, cfg.Overlap)
	gaps := detectGaps(out)
	bounds := buildBounds(out, gaps)

	tl := Timeline{
		Periods:   out,
		Gaps:      gaps,
		Bounds:    bounds,
		Timescale: ts,
	}
	if len(dupErrs) > 0 {
		return tl, &duplicateIDBatch{errs: dupErrs}
	}
	return tl, nil
}

// duplicateIDBatch groups every repeated id from one manifest while keeping
// the normalized timeline usable. errors.As can still extract a single
// DuplicateIDError for callers that only need the first occurrence.
type duplicateIDBatch struct {
	errs []error
}

func (e *duplicateIDBatch) Error() string {
	msg := "dash: duplicate Period ids: "
	for i, err := range e.errs {
		if i > 0 {
			msg += "; "
		}
		msg += err.Error()
	}
	return msg
}

func (e *duplicateIDBatch) Unwrap() []error { return e.errs }

// IsDuplicateIDError reports whether err is (or wraps) one or more repeated
// Period id reports. Duplicate ids are survivable: the timeline is still
// returned with distinct UIDs.
func IsDuplicateIDError(err error) bool {
	if err == nil {
		return false
	}
	var single *DuplicateIDError
	if errors.As(err, &single) {
		return true
	}
	var batch *duplicateIDBatch
	return errors.As(err, &batch)
}

// inferDurations fills a zero duration from the next period's start. The last
// zero-duration period cannot be inferred and is rejected: an open-ended live
// period must be marked explicitly by the parser instead of guessing.
func inferDurations(sorted []InputPeriod) error {
	for i := range sorted {
		if !sorted[i].Duration.IsZero() {
			continue
		}
		if i == len(sorted)-1 {
			return fmt.Errorf("dash: period %q has no duration and no successor", sorted[i].ID)
		}
		d := sorted[i+1].Start.Sub(sorted[i].Start)
		if d.Cmp(NewRat(0, 1)) < 0 {
			return fmt.Errorf("dash: period %q has negative inferred duration", sorted[i].ID)
		}
		sorted[i].Duration = d
	}
	return nil
}

// resolveOverlaps enforces a single owner for every presentation tick.
//
// Periods are visited in the deterministic sorted order. Each new period
// claims its interval against every earlier one:
//   - zero-duration or fully enclosed periods are marked Contained and removed
//     from playback;
//   - PreferNewer truncates the earlier period at the new start;
//   - PreferOlder shifts the new start to the earlier period's end.
//
// Trimmed stores how much of a period's declared interval was discarded so the
// segment-to-media mapping can skip exactly that much data.
func resolveOverlaps(periods []Period, policy OverlapPolicy) {
	for i := 1; i < len(periods); i++ {
		cur := &periods[i]
		if cur.Duration.IsZero() {
			cur.Kind = PeriodContained
			continue
		}
		for j := 0; j < i; j++ {
			prev := &periods[j]
			if prev.Kind == PeriodContained {
				continue
			}
			prevEnd := prev.End()
			curEnd := cur.End()
			if cur.Start.Cmp(prevEnd) >= 0 {
				continue // disjoint
			}
			if curEnd.Cmp(prevEnd) <= 0 {
				// Fully enclosed: it never owns an interval.
				cur.Kind = PeriodContained
				cur.Trimmed = cur.Duration
				cur.Duration = Rat{Num: 0, Den: cur.Duration.Den}
				break
			}
			switch policy {
			case OverlapPreferNewer:
				cut := prevEnd.Sub(cur.Start)
				prev.Trimmed = prev.Trimmed.Add(cut)
				prev.Duration = cur.Start.Sub(prev.Start)
				prev.Kind = PeriodEarlyTerminated
				if prev.Duration.IsZero() {
					prev.Kind = PeriodContained
				}
			case OverlapPreferOlder:
				cur.Start = prevEnd
				cur.Duration = curEnd.Sub(cur.Start)
			}
		}
	}
}

// detectGaps returns the uncovered intervals between consecutive playable
// periods. Contained periods are skipped so they cannot manufacture gaps.
func detectGaps(periods []Period) []Gap {
	var gaps []Gap
	var lastEnd *Rat
	for i := range periods {
		p := &periods[i]
		if p.Kind == PeriodContained {
			continue
		}
		if lastEnd != nil && p.Start.Cmp(*lastEnd) > 0 {
			gaps = append(gaps, Gap{From: *lastEnd, To: p.Start})
		}
		end := p.End()
		lastEnd = &end
	}
	return gaps
}

// buildBounds materializes every transition point in sorted order. Period
// starts and ends interleave with gap markers so a player can walk one slice
// instead of recomputing comparisons at runtime.
func buildBounds(periods []Period, gaps []Gap) []Bound {
	var b []Bound
	for i := range periods {
		p := &periods[i]
		if p.Kind == PeriodContained {
			continue
		}
		b = append(b,
			Bound{At: p.Start, Kind: BoundPeriodStart, UID: p.UID},
			Bound{At: p.End(), Kind: BoundPeriodEnd, UID: p.UID},
		)
	}
	for _, g := range gaps {
		b = append(b,
			Bound{At: g.From, Kind: BoundGapStart, UID: -1},
			Bound{At: g.To, Kind: BoundGapEnd, UID: -1},
		)
	}
	sort.SliceStable(b, func(i, j int) bool {
		if c := b[i].At.Cmp(b[j].At); c != 0 {
			return c < 0
		}
		return b[i].Kind < b[j].Kind
	})
	return b
}
