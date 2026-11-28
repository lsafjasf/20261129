package dash

import "sort"

// StepKind enumerates the deterministic operations a player executes at a
// period boundary. Ordering within one switch is defined by Step order in the
// returned plan, never by map iteration or manifest string comparison.
type StepKind int

const (
	// StepFlushGap is emitted for an uncovered interval. The renderer advances
	// its clock by the gap length and signals a discontinuity; no samples are
	// synthesized.
	StepFlushGap StepKind = iota
	// StepFinishOld drains already buffered samples of the outgoing period up
	// to its (possibly trimmed) end before touching the new decoder.
	StepFinishOld
	// StepDrainDecoder waits until the outgoing decoder reaches the boundary
	// sample. For audio this is what prevents an audible restart.
	StepDrainDecoder
	// StepHoldClock keeps the presentation clock running across the handoff so
	// the new period's first sample carries the correct absolute timestamp.
	StepHoldClock
	// StepMatchIdentity compares fingerprints across old and new timelines to
	// decide whether the decoder pipeline can be reused.
	StepMatchIdentity
	// StepReusePipeline keeps the existing codec/decoder when fingerprints
	// match; init segments are not reloaded and audio is not restarted.
	StepReusePipeline
	// StepReinitPipeline performs a full init-segment load and decoder reset,
	// used only when fingerprints differ.
	StepReinitPipeline
	// StepPrimeDecoder feeds the new period's first samples while the old
	// decoder is still audible, so no silence gap occurs.
	StepPrimeDecoder
	// StepPresentFirst renders the first sample of the new period at the exact
	// boundary on the shared presentation clock.
	StepPresentFirst
)

// Step is one ordered, side-effect-free description of a player action.
type Step struct {
	Kind StepKind
	// FromUID and ToUID are -1 when not applicable (e.g. gap handling).
	FromUID int
	ToUID   int
	// At is the presentation time at which the action executes.
	At Rat
	// Reused reports whether the pipeline is kept across the boundary.
	Reused bool
	// Detail carries a stable, machine-readable reason for diagnostics.
	Detail string
}

// Plan is the complete deterministic switch sequence for one boundary.
type Plan struct {
	At      Rat
	Steps   []Step
	FromUID int
	ToUID   int
	Gap     *Gap
	Reused  bool
	Reason  string
}

// identity records how a period in a refreshed manifest relates to the
// previously known timeline.
type identity struct {
	uid     int
	matched bool
	fromUID int
	reason  string
}

// MatchIdentities pairs periods of an old and a new timeline. Period@id is
// ignored for matching; the decision is:

//  1. identical AdaptationSet fingerprints (codec/init/template), and
//  2. overlapping or touching presentation interval.
//
// A pipeline is reusable by a whole chain of periods, so one old period may be
// referenced by several new ones; ties resolve by smaller old UID so the
// result stays stable across runs.
func MatchIdentities(oldTL, newTL Timeline) map[int]identity {
	out := map[int]identity{}
	// Deterministic new-side iteration order.
	newUIDs := make([]int, 0, len(newTL.Periods))
	for _, p := range newTL.Periods {
		if p.Kind != PeriodContained {
			newUIDs = append(newUIDs, p.UID)
		}
	}
	sort.Ints(newUIDs)

	for _, nu := range newUIDs {
		np := mustPeriod(newTL, nu)
		best := -1
		bestReason := "no overlapping fingerprint match"
		for oi := range oldTL.Periods {
			op := &oldTL.Periods[oi]
			if op.Kind == PeriodContained {
				continue
			}
			if !intervalsTouch(op.Start, op.End(), np.Start, np.End()) {
				continue
			}
			if separatedByGap(oldTL, newTL, op, np) {
				bestReason = "matching fingerprint but a gap separates the periods"
				continue
			}
			if !fingerprintsEqual(op.Sets, np.Sets) {
				continue
			}
			if best == -1 || op.UID < best {
				best = op.UID
				bestReason = "fingerprint match with touching interval"
			}
		}
		id := identity{uid: nu, reason: bestReason}
		if best >= 0 {
			id.matched = true
			id.fromUID = best
		}
		out[nu] = id
	}
	return out
}

func mustPeriod(tl Timeline, uid int) *Period {
	p, err := tl.byUID(uid)
	if err != nil {
		panic(err)
	}
	return p
}

// intervalsTouch reports whether [aStart,aEnd) and [bStart,bEnd) overlap or
// share an endpoint.
func intervalsTouch(aStart, aEnd, bStart, bEnd Rat) bool {
	return aStart.Cmp(bEnd) <= 0 && bStart.Cmp(aEnd) <= 0
}

// separatedByGap reports whether an old and new period, though touching or
// overlapping geometrically, are broken by an uncovered interval recorded on
// either timeline. Across a real gap the clock must discontinue, so the
// pipeline cannot be silently reused.
func separatedByGap(oldTL, newTL Timeline, op, np *Period) bool {
	for _, g := range oldTL.Gaps {
		if gapLiesBetween(g, op.End(), np.Start) {
			return true
		}
	}
	for _, g := range newTL.Gaps {
		if gapLiesBetween(g, op.End(), np.Start) {
			return true
		}
	}
	return false
}

func gapLiesBetween(g Gap, left, right Rat) bool {
	lo, hi := left, right
	if lo.Cmp(hi) > 0 {
		lo, hi = hi, lo
	}
	return g.From.Cmp(lo) >= 0 && g.To.Cmp(hi) <= 0
}

// fingerprintsEqual compares adaptation sets in a deterministic order: the
// sorted set of (contentType,role,lang,fingerprint) tuples must be identical.
func fingerprintsEqual(a, b []AdaptationSet) bool {
	key := func(s AdaptationSet) string {
		return s.ContentType + "|" + s.Role + "|" + s.Lang + "|" + s.Fingerprint
	}
	if len(a) != len(b) {
		return false
	}
	ka := make([]string, len(a))
	kb := make([]string, len(b))
	for i := range a {
		ka[i] = key(a[i])
	}
	for i := range b {
		kb[i] = key(b[i])
	}
	sort.Strings(ka)
	sort.Strings(kb)
	for i := range ka {
		if ka[i] != kb[i] {
			return false
		}
	}
	return true
}
