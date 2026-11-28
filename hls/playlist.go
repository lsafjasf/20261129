// Package hls parses the media-playlist timing and SCTE-35 cue tags needed by
// the ad-break planner.
package hls

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"scte35planner/scte35"
)

// CueType identifies the SCTE-35 related HLS tag.
type CueType string

const (
	CueOut        CueType = "cue-out"
	CueOutCont    CueType = "cue-out-cont"
	CueIn         CueType = "cue-in"
	CueSCTE35     CueType = "scte35"
	CueUnknown    CueType = "unknown"
	SCTE35TagName         = "#EXT-X-SCTE35"
)

// Segment is one media segment and its cumulative playlist timing.
type Segment struct {
	Index           int     `json:"index"`
	MediaSequence   int     `json:"media_sequence"`
	URI             string  `json:"uri"`
	Duration        float64 `json:"duration"`
	Start           float64 `json:"start"`
	End             float64 `json:"end"`
	Discontinuity   bool    `json:"discontinuity,omitempty"`
	ProgramDateTime string  `json:"program_date_time,omitempty"`
}

// CueTag is a cue tag resolved to the segment that starts at SegmentIndex.
type CueTag struct {
	Type         CueType     `json:"type"`
	SegmentIndex int         `json:"segment_index"`
	PlaylistTime float64     `json:"playlist_time"`
	Duration     float64     `json:"duration,omitempty"`
	HasDuration  bool        `json:"has_duration,omitempty"`
	Elapsed      float64     `json:"elapsed,omitempty"`
	RawSCTE35    string      `json:"raw_scte35,omitempty"`
	SCTE35       *scte35.Cue `json:"scte35,omitempty"`
	ParseError   string      `json:"parse_error,omitempty"`
	Line         int         `json:"line"`
}

// Playlist contains parsed segments and cue tags in file order.
type Playlist struct {
	MediaSequence  int
	TargetDuration float64
	Segments       []Segment
	Cues           []CueTag
	TotalDuration  float64
}

// ParsePlaylist parses an HLS media playlist. Master-playlist variant URIs are
// ignored because segment timing is only defined by EXTINF.
func ParsePlaylist(r io.Reader) (*Playlist, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	playlist := &Playlist{}
	lineNumber := 0
	var pendingDuration float64
	var pendingDurationSet bool
	var pendingDiscontinuity bool
	var pendingProgramDateTime string
	var pendingCues []CueTag
	elapsed := 0.0

	flushSegment := func(uri string) {
		index := len(playlist.Segments)
		segment := Segment{
			Index:           index,
			MediaSequence:   playlist.MediaSequence + index,
			URI:             uri,
			Duration:        pendingDuration,
			Start:           elapsed,
			End:             elapsed + pendingDuration,
			Discontinuity:   pendingDiscontinuity,
			ProgramDateTime: pendingProgramDateTime,
		}
		elapsed = segment.End
		playlist.Segments = append(playlist.Segments, segment)
		playlist.TotalDuration = elapsed
		for i := range pendingCues {
			pendingCues[i].SegmentIndex = index
			pendingCues[i].PlaylistTime = segment.Start
			playlist.Cues = append(playlist.Cues, pendingCues[i])
		}
		pendingCues = nil
		pendingDuration = 0
		pendingDurationSet = false
		pendingDiscontinuity = false
		pendingProgramDateTime = ""
	}

	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#EXTINF:") {
			value := strings.TrimPrefix(line, "#EXTINF:")
			if comma := strings.IndexByte(value, ','); comma >= 0 {
				value = value[:comma]
			}
			duration, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || duration < 0 {
				return nil, fmt.Errorf("line %d: invalid EXTINF duration %q", lineNumber, value)
			}
			pendingDuration = duration
			pendingDurationSet = true
			continue
		}
		if strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"))
			sequence, err := strconv.Atoi(value)
			if err != nil || sequence < 0 {
				return nil, fmt.Errorf("line %d: invalid media sequence %q", lineNumber, value)
			}
			playlist.MediaSequence = sequence
			continue
		}
		if strings.HasPrefix(line, "#EXT-X-TARGETDURATION:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-TARGETDURATION:"))
			duration, err := strconv.ParseFloat(value, 64)
			if err != nil || duration <= 0 {
				return nil, fmt.Errorf("line %d: invalid target duration %q", lineNumber, value)
			}
			playlist.TargetDuration = duration
			continue
		}
		if line == "#EXT-X-DISCONTINUITY" {
			pendingDiscontinuity = true
			continue
		}
		if strings.HasPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"))
			if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
				pendingProgramDateTime = parsed.Format(time.RFC3339Nano)
			} else {
				pendingProgramDateTime = value
			}
			continue
		}
		if cue, ok := ParseCueTag(line); ok {
			cue.Line = lineNumber
			cue.SegmentIndex = len(playlist.Segments)
			cue.PlaylistTime = elapsed
			pendingCues = append(pendingCues, cue)
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}

		// A URI is a media segment only after EXTINF. Without EXTINF it is a
		// master-playlist variant and has no media timeline entry.
		if pendingDurationSet {
			flushSegment(line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read playlist: %w", err)
	}

	// Cues at the end have no following segment; retain them for diagnostics.
	for i := range pendingCues {
		pendingCues[i].SegmentIndex = len(playlist.Segments)
		pendingCues[i].PlaylistTime = elapsed
		playlist.Cues = append(playlist.Cues, pendingCues[i])
	}
	if len(playlist.Segments) == 0 && len(playlist.Cues) == 0 {
		return nil, errors.New("playlist contains no media segments or SCTE-35 cues")
	}
	return playlist, nil
}

// ParseFile is a convenience wrapper around ParsePlaylist.
func ParseFile(path string) (*Playlist, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ParsePlaylist(file)
}
