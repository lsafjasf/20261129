package planner

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"scte35planner/hls"
	"scte35planner/scte35"
)

const defaultEpsilon = 1e-6

type candidate struct {
	out         *hls.CueTag
	raw         *hls.CueTag
	segment     int
	playlistAt  float64
	start       float64
	startSource string
	duration    float64
	hasDuration bool
	eventID     *uint32
	idSource    string
	idKeys      []string
	cue         *scte35.Cue
}

type cueIn struct {
	tag     *hls.CueTag
	at      float64
	used    bool
	segment int
}

// Build aligns all unique cue-out events to segment starts and emits ordered
// ad-start/program-resume actions.
func Build(playlist *hls.Playlist, options Options) (*Schedule, error) {
	if playlist == nil || len(playlist.Segments) == 0 {
		return nil, errors.New("cannot plan ads without media segments")
	}
	if options.Epsilon <= 0 {
		options.Epsilon = defaultEpsilon
	}
	schedule := &Schedule{Segments: playlist.Segments}
	for i := range playlist.Cues {
		if playlist.Cues[i].ParseError != "" {
			schedule.Warnings = append(schedule.Warnings,
				fmt.Sprintf("line %d: %s", playlist.Cues[i].Line, playlist.Cues[i].ParseError))
		}
	}

	rawByPosition := make(map[int][]*hls.CueTag)
	for i := range playlist.Cues {
		cueTag := &playlist.Cues[i]
		if cueTag.Type == hls.CueSCTE35 {
			rawByPosition[cueTag.SegmentIndex] = append(rawByPosition[cueTag.SegmentIndex], cueTag)
		}
	}

	usedRaw := make(map[*hls.CueTag]bool)
	var candidates []candidate
	var cueIns []*cueIn
	for i := range playlist.Cues {
		cueTag := &playlist.Cues[i]
		switch cueTag.Type {
		case hls.CueOut:
			var raw *hls.CueTag
			for _, rawTag := range rawByPosition[cueTag.SegmentIndex] {
				if !usedRaw[rawTag] {
					raw = rawTag
					usedRaw[rawTag] = true
					break
				}
			}
			candidates = append(candidates, makeCandidate(playlist, cueTag, raw))
		case hls.CueIn:
			cueIns = append(cueIns, &cueIn{
				tag:     cueTag,
				at:      resolveCueTime(cueTag),
				segment: cueTag.SegmentIndex,
			})
		}
	}

	for _, rawTags := range rawByPosition {
		for _, rawTag := range rawTags {
			if usedRaw[rawTag] || rawTag.SCTE35 == nil {
				continue
			}
			if isResumeCue(rawTag.SCTE35) {
				continue
			}
			candidates = append(candidates, makeCandidate(playlist, nil, rawTag))
			usedRaw[rawTag] = true
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].start != candidates[j].start {
			return candidates[i].start < candidates[j].start
		}
		return candidates[i].segment < candidates[j].segment
	})
	sort.SliceStable(cueIns, func(i, j int) bool {
		if cueIns[i].at != cueIns[j].at {
			return cueIns[i].at < cueIns[j].at
		}
		return cueIns[i].segment < cueIns[j].segment
	})

	seenIDs := make(map[string]int)
	seenNoID := make(map[string]int)
	unique := make([]candidate, 0, len(candidates))
	for _, c := range candidates {
		if first, duplicate := duplicateOf(c, seenIDs, seenNoID, options.Epsilon); duplicate {
			schedule.Duplicates = append(schedule.Duplicates, Duplicate{
				EventID:       c.eventID,
				FirstSegIndex: first,
				RepeatSegIdx:  c.segment,
			})
			schedule.Warnings = append(schedule.Warnings,
				fmt.Sprintf("ignored duplicate cue event %s at segment %d", idLabel(c.eventID), c.segment))
			continue
		}
		unique = append(unique, c)
	}
	for i, c := range unique {
		cueInLimit := math.Inf(1)
		if i+1 < len(unique) {
			cueInLimit = unique[i+1].start
		}
		adBreak, err := alignCandidate(playlist, c, cueIns, cueInLimit, options.Epsilon)
		if err != nil {
			return nil, err
		}
		schedule.AdBreaks = append(schedule.AdBreaks, adBreak)
	}

	for _, adBreak := range schedule.AdBreaks {
		schedule.Actions = append(schedule.Actions,
			Action{Kind: "ad-start", At: adBreak.AdStart, SegmentIndex: adBreak.AdStartSegment, EventID: adBreak.EventID},
			Action{Kind: "program-resume", At: adBreak.ProgramResume, SegmentIndex: adBreak.ResumeSegment, EventID: adBreak.EventID})
		if adBreak.EndMismatch > options.Epsilon {
			schedule.Warnings = append(schedule.Warnings,
				fmt.Sprintf("event %s CUE-IN differs from duration by %.3fs",
					idLabel(adBreak.EventID), adBreak.EndMismatch))
		}
	}
	return schedule, nil
}

func makeCandidate(playlist *hls.Playlist, out, raw *hls.CueTag) candidate {
	c := candidate{out: out, raw: raw}
	positionTag := out
	if positionTag == nil {
		positionTag = raw
	}
	if positionTag != nil {
		c.segment = positionTag.SegmentIndex
		c.playlistAt = positionTag.PlaylistTime
	}
	if out != nil {
		c.duration = out.Duration
		c.hasDuration = out.HasDuration
	}
	rawCue := (*scte35.Cue)(nil)
	if raw != nil {
		rawCue = raw.SCTE35
	} else if out != nil {
		rawCue = out.SCTE35
	}
	if rawCue != nil {
		c.cue = rawCue
		if !c.hasDuration {
			c.duration, c.hasDuration = rawCue.DurationSeconds()
		}
	}
	if c.cue != nil {
		c.start, c.startSource = effectiveCueStart(c.playlistAt, c.cue)
		if id, ok := c.cue.AdID(); ok {
			c.eventID = &id
			if c.cue.SpliceEventID != nil {
				c.idSource = "splice_event_id"
			} else {
				c.idSource = "segmentation_event_id"
			}
		}
		if c.cue.SpliceEventID != nil {
			c.idKeys = append(c.idKeys, fmt.Sprintf("splice:%d", *c.cue.SpliceEventID))
		}
		if c.cue.SegmentationID != nil {
			c.idKeys = append(c.idKeys, fmt.Sprintf("segmentation:%d", *c.cue.SegmentationID))
		}
	} else {
		c.start, c.startSource = c.playlistAt, "playlist"
	}
	return c
}

func effectiveCueStart(playlistAt float64, cue *scte35.Cue) (float64, string) {
	if pts, ok := cue.AdjustedPTSSeconds(); ok {
		return pts, "pts_adjustment"
	}
	return playlistAt, "playlist"
}

func resolveCueTime(cueTag *hls.CueTag) float64 {
	if cueTag.SCTE35 != nil {
		if pts, ok := cueTag.SCTE35.AdjustedPTSSeconds(); ok {
			return pts
		}
	}
	return cueTag.PlaylistTime
}

func isResumeCue(cue *scte35.Cue) bool {
	if cue == nil || cue.SegmentationType == nil {
		return false
	}
	switch *cue.SegmentationType {
	case 0x11, 0x12, 0x14, 0x1A, 0x21, 0x23,
		0x31, 0x33, 0x35, 0x37, 0x39, 0x3B, 0x3D, 0x3F,
		0x41, 0x51:
		return true
	default:
		return false
	}
}

func duplicateOf(c candidate, seenIDs map[string]int, seenNoID map[string]int, epsilon float64) (int, bool) {
	if len(c.idKeys) > 0 {
		for _, key := range c.idKeys {
			if first, ok := seenIDs[key]; ok {
				return first, true
			}
		}
		for _, key := range c.idKeys {
			seenIDs[key] = c.segment
		}
		return 0, false
	}
	key := fingerprint(c.start, c.duration, epsilon)
	if first, ok := seenNoID[key]; ok {
		return first, true
	}
	seenNoID[key] = c.segment
	return 0, false
}

func fingerprint(start, duration, epsilon float64) string {
	quantum := math.Max(epsilon, 1e-6)
	return fmt.Sprintf("%.6f/%.6f",
		math.Round(start/quantum)*quantum,
		math.Round(duration/quantum)*quantum)
}

func idLabel(id *uint32) string {
	if id == nil {
		return "(none)"
	}
	return fmt.Sprintf("%d", *id)
}
