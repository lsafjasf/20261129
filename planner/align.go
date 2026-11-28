package planner

import (
	"fmt"
	"math"

	"scte35planner/hls"
)

func alignCandidate(
	playlist *hls.Playlist,
	c candidate,
	cueIns []*cueIn,
	cueInLimit float64,
	epsilon float64,
) (AdBreak, error) {
	if c.segment >= len(playlist.Segments) {
		return AdBreak{}, fmt.Errorf("cue event %s has no following segment", idLabel(c.eventID))
	}
	startIndex, ok := boundaryAtOrAfter(playlist.Segments, c.start, epsilon)
	if !ok {
		return AdBreak{}, fmt.Errorf("cue event %s starts after the playlist ends", idLabel(c.eventID))
	}
	// A cue cannot take effect before the segment it annotates. This clamp also
	// protects against a PTS base that is a few ticks behind EXTINF rounding.
	if startIndex < c.segment {
		startIndex = c.segment
	}
	adStart := playlist.Segments[startIndex].Start

	var explicit *cueIn
	for _, in := range cueIns {
		if in.used || in.segment <= c.segment {
			continue
		}
		if in.at >= cueInLimit-epsilon {
			break
		}
		if in.at+epsilon < adStart {
			continue
		}
		explicit = in
		break
	}

	requestedEnd := c.start + c.duration
	hasEnd := c.hasDuration
	endMismatch := 0.0
	if explicit != nil {
		explicit.used = true
		if hasEnd {
			endMismatch = math.Abs(explicit.at - requestedEnd)
		}
		requestedEnd = explicit.at
		hasEnd = true
	}
	if !hasEnd {
		return AdBreak{}, fmt.Errorf("cue event %s has neither break duration nor CUE-IN", idLabel(c.eventID))
	}
	if requestedEnd < adStart-epsilon {
		requestedEnd = adStart
	}

	resumeIndex, ok := boundaryAtOrAfter(playlist.Segments, requestedEnd, epsilon)
	if !ok {
		return AdBreak{}, fmt.Errorf("cue event %s resumes after the playlist ends", idLabel(c.eventID))
	}
	resume := playlist.Segments[resumeIndex].Start

	breakInfo := AdBreak{
		EventID:          c.eventID,
		IDSource:         c.idSource,
		CueSegment:       c.segment,
		CueTime:          c.start,
		RequestedStart:   c.start,
		RequestedEnd:     requestedEnd,
		Duration:         c.duration,
		HasDuration:      c.hasDuration,
		AdStart:          adStart,
		AdStartSegment:   startIndex,
		ProgramResume:    resume,
		ResumeSegment:    resumeIndex,
		AlignedDuration:  resume - adStart,
		StartCorrection:  adStart - c.start,
		ResumeCorrection: resume - requestedEnd,
		ExplicitCueIn:    explicit != nil,
		EndMismatch:      endMismatch,
	}
	if c.cue != nil {
		breakInfo.PTSAdjustment = c.cue.PTSAdjustment
		breakInfo.PTSAdjustmentSec = float64(c.cue.PTSAdjustment) / 90000
		if pts, ok := c.cue.AdjustedPTS(); ok {
			breakInfo.AdjustedPTS = pts
			breakInfo.HasPTS = true
		}
		if c.cue.SpliceTime != nil {
			breakInfo.SplicePTS = c.cue.SpliceTime.PTS
		}
	}
	return breakInfo, nil
}

func boundaryAtOrAfter(segments []hls.Segment, at, epsilon float64) (int, bool) {
	for i := range segments {
		if at <= segments[i].Start+epsilon {
			return i, true
		}
	}
	return 0, false
}
