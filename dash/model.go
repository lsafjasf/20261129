package dash

// PeriodKind distinguishes regular periods from MPD transition styles that
// carry special timing semantics.
type PeriodKind int

const (
	// PeriodNormal is an ordinary MPD Period.
	PeriodNormal PeriodKind = iota
	// PeriodEarlyTerminated ends before its declared duration because the
	// following period starts earlier (overlap resolution).
	PeriodEarlyTerminated
	// PeriodContained is fully enclosed by another period and never plays.
	PeriodContained
)

// AdaptationSet is the subset of an MPD AdaptationSet needed for timeline
// mapping and deterministic switching. All times are exact rationals so that
// mixed timescales never force a float comparison.
type AdaptationSet struct {
	// ContentType is "audio", "video" or another MIME-style content type.
	ContentType string
	// Role is the primary Role@value, e.g. "main". Empty when absent.
	Role string
	// Lang is AdaptationSet@lang (RFC 5646 tag), empty when absent.
	Lang string
	// Timescale is MediaPresentationDescription-level or Representation-level
	// SegmentTemplate@timescale. Defaults to 1 when unset.
	Timescale int64
	// PTO is @presentationTimeOffset expressed on Timescale. It is the media
	// time of the first sample of the enclosing period.
	PTO Rat
	// Fingerprint identifies the codec/init/representation set across
	// manifest refreshes. String comparison of Period@id alone is explicitly
	// not sufficient; this value must be derived from codec, representations,
	// SegmentTemplate and initialization data.
	Fingerprint string
}

// InputPeriod is one Period element as parsed from an MPD. Start and Duration
// use the MPD timeline (units of seconds, kept as rationals); a zero-value
// Duration means "infer from the next period start".
type InputPeriod struct {
	// ID is Period@id. It is NOT assumed unique: manifests reuse ids across
	// refreshes and some encoders emit duplicate ids in a single MPD.
	ID string
	// Order is the document order index of the Period within the MPD.
	Order int
	Start Rat
	// Duration is Period@duration; zero means infer.
	Duration Rat
	Kind     PeriodKind
	Sets     []AdaptationSet
}

// OverlapPolicy selects how overlapping periods are resolved. Resolution is
// the only configurable part; the ordering rules themselves are fixed.
type OverlapPolicy int

const (
	// OverlapPreferNewer truncates the earlier period at the later period's
	// start. This matches DASH-IF live behavior where a newer manifest
	// supersedes buffered content.
	OverlapPreferNewer OverlapPolicy = iota
	// OverlapPreferOlder keeps the earlier period and shifts the later one to
	// start when the earlier one ends, preserving already buffered media.
	OverlapPreferOlder
)

// Config controls timeline normalization.
type Config struct {
	Overlap OverlapPolicy
	// TimelineTimescale is the common tick rate onto which every normalized
	// boundary is converted (e.g. 90000 for a video-driven player).
	TimelineTimescale int64
}

// BoundKind marks what a Timeline boundary represents.
type BoundKind int

const (
	BoundPeriodStart BoundKind = iota
	BoundPeriodEnd
	BoundGapStart
	BoundGapEnd
)

// Bound is one immutable point on the unified presentation timeline.
type Bound struct {
	At   Rat
	Kind BoundKind
	// UID is the stable identity of the period owning this boundary.
	UID int
}

// Gap is a presentation interval that no period covers. Players must insert a
// discontinuity; the gap is never silently filled with fabricated timestamps.
type Gap struct {
	From Rat
	To   Rat
}

// Period is a normalized period: identity is stable, start/duration are exact
// and mutually consistent, and overlap trimming is already applied.
type Period struct {
	// UID is the unique identity assigned by the normalizer. It never equals
	// a manifest id and is never reused within a timeline run.
	UID int
	// ManifestID records Period@id for diagnostics only.
	ManifestID string
	Order      int
	Kind       PeriodKind
	Start      Rat
	Duration   Rat
	// Trimmed is media time, in presentation units, removed from the declared
	// interval by overlap resolution. Zero for untrimmed periods.
	Trimmed Rat
	Sets    []AdaptationSet
}

// End returns Start+Duration.
func (p Period) End() Rat { return p.Start.Add(p.Duration) }

// Timeline is the normalized, deterministic view of an MPD.
type Timeline struct {
	Periods   []Period
	Gaps      []Gap
	Bounds    []Bound
	Timescale int64
}

// AtTime returns the period covering presentation time t, or nil when t is in
// a gap or beyond the end of the timeline.
func (tl Timeline) AtTime(t Rat) *Period {
	for i := range tl.Periods {
		p := &tl.Periods[i]
		if t.Cmp(p.Start) >= 0 && t.Cmp(p.End()) < 0 {
			return p
		}
	}
	return nil
}
