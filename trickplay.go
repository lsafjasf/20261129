// Package trickplay builds a PTS-anchored thumbnail timeline for VOD scrubbing.
//
// The timeline is deliberately not derived from a nominal GOP length. Media
// times are always computed from the keyframe PTS values supplied by the
// caller, so uneven GOPs and rendition changes cannot accumulate drift.
package trickplay

import "time"

// Keyframe is one decodable I-frame in a rendition. PTS is the presentation
// timestamp used for the visible timeline; DTS is kept for decode scheduling.
// Width and Height override the rendition dimensions when non-zero, which is
// useful for streams that change resolution inside one rendition.
type Keyframe struct {
	PTS    time.Duration
	DTS    time.Duration
	Width  int
	Height int
}

// Rendition is one quality level of the same VOD asset. Keyframes may be in
// decode order; Build sorts them by PTS.
type Rendition struct {
	ID        string
	Width     int
	Height    int
	Keyframes []Keyframe
}

// Variant is a keyframe from one rendition at a timeline position.
type Variant struct {
	RenditionID string
	PTS         time.Duration
	DTS         time.Duration
	Width       int
	Height      int
}

// Entry is one keyframe position on the main timeline. Variants contains the
// alternatives at that position, allowing a resolution switch without moving
// the timeline position.
type Entry struct {
	// MainTime is the keyframe position relative to Timeline.Origin.
	MainTime time.Duration
	// EndTime is the next keyframe position, or Timeline.Duration for the last
	// entry. It reflects the actual PTS distance, not a configured GOP.
	EndTime  time.Duration
	Variants []Variant
}

// Resolution identifies one output picture size.
type Resolution struct {
	Width  int
	Height int
}

// Timeline is an immutable, PTS-indexed list of keyframe positions.
type Timeline struct {
	// Origin is the absolute PTS that maps to main-timeline time zero.
	Origin   time.Duration
	Duration time.Duration
	Entries  []Entry
}

// Thumbnail identifies the exact I-frame that should be rendered for a target.
// MainTime is the frame's real position on the main timeline. Target is the
// position the caller requested; their difference is the unavoidable keyframe
// quantization, never a cumulative drift.
type Thumbnail struct {
	Variant
	Target   time.Duration
	MainTime time.Duration
}

// Lag reports how far the selected I-frame is behind the requested time. It is
// negative only when Target is before the first available keyframe.
func (t Thumbnail) Lag() time.Duration {
	return t.Target - t.MainTime
}

// BuildOptions controls timeline normalization.
type BuildOptions struct {
	// Origin is the absolute PTS mapped to time zero. If nil, the earliest
	// keyframe PTS is used.
	Origin *time.Duration
	// Duration is the main-timeline duration. It must be positive.
	Duration time.Duration
	// MergeWindow groups keyframes from different renditions when their PTS
	// differ by at most this amount. Zero merges exact PTS matches only.
	MergeWindow time.Duration
}
