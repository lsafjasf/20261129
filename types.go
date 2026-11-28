// Package bdav validates BDAV/BDMV clip indexes and maps playlist chapters
// to concrete access units in an M2TS clip.
package bdav

import (
	"errors"
	"fmt"
	"time"
)

const (
	// SourcePacketSize is the size of a BDAV source packet: a four-byte
	// arrival-time header followed by a 188-byte MPEG-TS packet.
	SourcePacketSize = 192
	// TSPacketSize is the size of a raw MPEG-TS packet.
	TSPacketSize = 188
	// TickRate is the clock used by CLPI EP_map and playlist in/out times.
	TickRate = 45000
	// PTSTickRate is the 90 kHz clock encoded in PES headers.
	PTSTickRate = 90000
)

var (
	// ErrNotCLPI and ErrNotMPLS report a mismatching file signature.
	ErrNotCLPI = errors.New("bdav: not a CLPI file")
	ErrNotMPLS = errors.New("bdav: not an MPLS/BDAV playlist file")
	// ErrEPMapMissing means that no usable EP_map exists for the requested
	// stream. Callers must not substitute source packet zero.
	ErrEPMapMissing = errors.New("bdav: EP-map is missing")
	// ErrChapterNotIndexed means that the chapter target lies outside the
	// valid EP-map range. Callers must not substitute source packet zero.
	ErrChapterNotIndexed = errors.New("bdav: chapter target is not indexed")
	// ErrTimestampNotFound means that the actual clip contains no access unit
	// with a usable timestamp for the requested stream.
	ErrTimestampNotFound = errors.New("bdav: timestamp not found in clip")
)

// MediaTime is a BDAV presentation timestamp in 45 kHz ticks.
type MediaTime int64

func (t MediaTime) Seconds() float64 {
	return float64(t) / TickRate
}

func (t MediaTime) Duration() time.Duration {
	return time.Duration(float64(t) / TickRate * float64(time.Second))
}

// String formats a media timestamp as HH:MM:SS.mmm.
func (t MediaTime) String() string {
	if t < 0 {
		return "-" + (-t).String()
	}
	ticks := int64(t)
	hours := ticks / (TickRate * 3600)
	ticks %= TickRate * 3600
	minutes := ticks / (TickRate * 60)
	ticks %= TickRate * 60
	seconds := ticks / TickRate
	millis := (ticks % TickRate) * 1000 / TickRate
	return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, minutes, seconds, millis)
}

// PTS90 is a 90 kHz PES timestamp.
type PTS90 int64

func (p PTS90) MediaTime() MediaTime {
	return MediaTime(p / 2)
}

// Severity identifies whether a validation finding blocks chapter mapping.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Issue is a validation or mapping finding. SPN is nil when the issue is not
// tied to a particular source packet.
type Issue struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	PID      *uint16  `json:"pid,omitempty"`
	SPN      *uint32  `json:"spn,omitempty"`
	Entry    *int     `json:"entry,omitempty"`
	Message  string   `json:"message"`
}

func uint16Ptr(v uint16) *uint16 { return &v }
func uint32Ptr(v uint32) *uint32 { return &v }
func intPtr(v int) *int          { return &v }

// EPValidation is the result of comparing one CLPI EP-map stream with the
// access units actually found in the clip.
type EPValidation struct {
	PID          uint16  `json:"pid"`
	StreamType   byte    `json:"streamType"`
	Entries      int     `json:"entries"`
	ValidEntries int     `json:"validEntries"`
	Issues       []Issue `json:"issues"`
}

// ValidationReport contains all findings for a CLPI/clip pair.
type ValidationReport struct {
	CLPI       *CLPI          `json:"-"`
	Clip       *ClipIndex     `json:"-"`
	Streams    []EPValidation `json:"streams"`
	Issues     []Issue        `json:"issues"`
	Valid      bool           `json:"valid"`
	ErrorCount int            `json:"errorCount"`
}

func (r *ValidationReport) add(issue Issue) {
	r.Issues = append(r.Issues, issue)
	if issue.Severity == SeverityError {
		r.ErrorCount++
		r.Valid = false
	}
}

// ChapterMapping is one chapter's resolved position in the clip.
type ChapterMapping struct {
	Index        int       `json:"index"`
	MarkType     byte      `json:"markType"`
	PlayItemRef  uint16    `json:"playItemRef"`
	ClipID       string    `json:"clipId,omitempty"`
	TargetTime   MediaTime `json:"targetTime"`
	EPMappedSPN  uint32    `json:"epMappedSpn"`
	EPMappedTime MediaTime `json:"epMappedTime"`
	SPN          uint32    `json:"spn"`
	PacketOffset int64     `json:"packetOffset"`
	MediaTime    MediaTime `json:"mediaTime"`
	PTS90        PTS90     `json:"pts90"`
	PID          uint16    `json:"pid"`
	Corrected    bool      `json:"corrected"`
	Issues       []Issue   `json:"issues,omitempty"`
}

// ChapterReport is returned by ResolveChapters.
type ChapterReport struct {
	Mappings   []ChapterMapping `json:"mappings"`
	Issues     []Issue          `json:"issues"`
	Valid      bool             `json:"valid"`
	ErrorCount int              `json:"errorCount"`
}

func (r *ChapterReport) add(issue Issue) {
	r.Issues = append(r.Issues, issue)
	if issue.Severity == SeverityError {
		r.ErrorCount++
		r.Valid = false
	}
}
