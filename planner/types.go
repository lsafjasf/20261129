// Package planner aligns SCTE-35 cue timing to HLS segment boundaries.
package planner

import (
	"scte35planner/hls"
	"scte35planner/scte35"
)

// Options controls boundary and duplicate handling.
type Options struct {
	// Epsilon is the maximum difference, in seconds, still treated as an exact
	// segment boundary. Zero uses 1 microsecond.
	Epsilon float64
}

// AdBreak is one deduplicated cue-out aligned to playlist segments.
type AdBreak struct {
	EventID          *uint32 `json:"event_id,omitempty"`
	IDSource         string  `json:"id_source,omitempty"`
	CueSegment       int     `json:"cue_segment"`
	CueTime          float64 `json:"cue_time"`
	PTSAdjustment    uint64  `json:"pts_adjustment"`
	PTSAdjustmentSec float64 `json:"pts_adjustment_seconds"`
	SplicePTS        uint64  `json:"splice_pts,omitempty"`
	AdjustedPTS      uint64  `json:"adjusted_pts,omitempty"`
	HasPTS           bool    `json:"has_pts"`
	RequestedStart   float64 `json:"requested_start"`
	RequestedEnd     float64 `json:"requested_end"`
	Duration         float64 `json:"duration"`
	HasDuration      bool    `json:"has_duration"`

	AdStart          float64 `json:"ad_start"`
	AdStartSegment   int     `json:"ad_start_segment"`
	ProgramResume    float64 `json:"program_resume"`
	ResumeSegment    int     `json:"resume_segment"`
	AlignedDuration  float64 `json:"aligned_duration"`
	StartCorrection  float64 `json:"start_correction"`
	ResumeCorrection float64 `json:"resume_correction"`
	ExplicitCueIn    bool    `json:"explicit_cue_in"`
	EndMismatch      float64 `json:"duration_end_mismatch,omitempty"`
}

// Duplicate records a cue-out suppressed by an earlier event ID.
type Duplicate struct {
	EventID       *uint32 `json:"event_id,omitempty"`
	FirstSegIndex int     `json:"first_segment"`
	RepeatSegIdx  int     `json:"repeat_segment"`
}

// Action is an ordered stream transition. Kind is "ad-start" or
// "program-resume".
type Action struct {
	Kind         string  `json:"kind"`
	At           float64 `json:"at"`
	SegmentIndex int     `json:"segment_index"`
	EventID      *uint32 `json:"event_id,omitempty"`
}

// Schedule is the complete verification result.
type Schedule struct {
	Segments   []hls.Segment `json:"segments"`
	AdBreaks   []AdBreak     `json:"ad_breaks"`
	Actions    []Action      `json:"actions"`
	Duplicates []Duplicate   `json:"duplicates,omitempty"`
	Warnings   []string      `json:"warnings,omitempty"`
}

// ParsedCue carries the raw and decoded cue used to build an ad break.
type ParsedCue struct {
	Tag *hls.CueTag
	Cue *scte35.Cue
}
