package livewindow

// RefKind identifies the kind of resource referencing media sequences.
type RefKind int

const (
	RefSubtitle RefKind = iota
	RefChapter
)

func (k RefKind) String() string {
	switch k {
	case RefSubtitle:
		return "subtitle"
	case RefChapter:
		return "chapter"
	}
	return "unknown"
}

// Reference is a resource (subtitle cue, chapter span, ...) that points at
// one or more media sequences.
type Reference struct {
	Kind RefKind
	ID   string
	Seqs []uint64
}

// RefStatus is the aggregate resolvability of a Reference.
type RefStatus int

const (
	// RefOK means every referenced sequence is resolvable.
	RefOK RefStatus = iota
	// RefStale means at least one sequence aged out of the window; the
	// reference must be dropped or rewritten, never fetched as-is.
	RefStale
	// RefBroken means at least one sequence is genuinely missing inside
	// the window; this indicates a data error worth surfacing.
	RefBroken
	// RefPending means the reference only points past the live edge.
	RefPending
)

func (s RefStatus) String() string {
	switch s {
	case RefOK:
		return "ok"
	case RefStale:
		return "stale"
	case RefBroken:
		return "broken"
	case RefPending:
		return "pending"
	}
	return "unknown"
}

// RefReport details how each sequence of a Reference resolved.
type RefReport struct {
	Ref      Reference
	Status   RefStatus
	AgedOut  []uint64
	Missing  []uint64
	Pending  []uint64
	Resolved []uint64
}

// Usable reports whether the reference may be served to clients as-is.
func (r RefReport) Usable() bool { return r.Status == RefOK }

// CheckReference classifies every sequence a resource points at and
// aggregates the result. Precedence: broken > stale > pending > ok, so a
// genuine gap is never masked by normal window aging.
func (w *Window) CheckReference(ref Reference) RefReport {
	rep := RefReport{Ref: ref, Status: RefOK}
	for _, seq := range ref.Seqs {
		switch w.StatusOf(seq) {
		case StatusResolvable:
			rep.Resolved = append(rep.Resolved, seq)
		case StatusAgedOut:
			rep.AgedOut = append(rep.AgedOut, seq)
		case StatusMissing:
			rep.Missing = append(rep.Missing, seq)
		case StatusNotYetAvailable:
			rep.Pending = append(rep.Pending, seq)
		}
	}
	switch {
	case len(rep.Missing) > 0:
		rep.Status = RefBroken
	case len(rep.AgedOut) > 0:
		rep.Status = RefStale
	case len(rep.Resolved) == 0 && len(rep.Pending) > 0:
		rep.Status = RefPending
	}
	return rep
}

// CheckReferences evaluates a batch of references against the window.
func (w *Window) CheckReferences(refs []Reference) []RefReport {
	reports := make([]RefReport, 0, len(refs))
	for _, ref := range refs {
		reports = append(reports, w.CheckReference(ref))
	}
	return reports
}
