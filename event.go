package dvbepg

import (
	"sort"
	"strings"
	"time"
	"unicode"
)

// Service identifies a DVB service. A service_id alone is not globally unique:
// the original network and transport stream ids are part of its identity.
type Service struct {
	OriginalNetworkID uint16 `json:"original_network_id"`
	TransportStreamID uint16 `json:"transport_stream_id"`
	ServiceID         uint16 `json:"service_id"`
}

// Event is one EIT schedule event. Version is the five-bit EIT section
// version_number, not a free-form revision field.
type Event struct {
	Service   Service       `json:"service"`
	EventID   uint16        `json:"event_id"`
	Version   uint8         `json:"version"`
	Start     time.Time     `json:"start"`
	Duration  time.Duration `json:"duration"`
	Title     string        `json:"title,omitempty"`
	ShortText string        `json:"short_text,omitempty"`
	Extended  string        `json:"extended,omitempty"`
	Running   RunningStatus `json:"running_status,omitempty"`
	Scrambled bool          `json:"scrambled,omitempty"`
	Cancelled bool          `json:"cancelled,omitempty"`
}

// RunningStatus is the DVB running_status field.
type RunningStatus uint8

const (
	RunningUndefined  RunningStatus = 0
	RunningNotRunning RunningStatus = 1
	RunningStartsSoon RunningStatus = 2
	RunningPaused     RunningStatus = 3
	RunningRunning    RunningStatus = 4
)

// EventKey is the stable identity of an event within a service. EIT repeats
// the same event in multiple sections, so the start time and title must not be
// part of this key.
type EventKey struct {
	Service Service
	EventID uint16
}

// VersionKey identifies one revision of an event.
type VersionKey struct {
	Service Service
	EventID uint16
	Version uint8
}

// Key returns the stable identity used for merging.
func (e Event) Key() EventKey {
	return EventKey{Service: e.Service, EventID: e.EventID}
}

// VersionKey returns the event identity including its EIT version.
func (e Event) VersionKey() VersionKey {
	return VersionKey{Service: e.Service, EventID: e.EventID, Version: NormalizeVersion(e.Version)}
}

// End returns the absolute end time. Unlike a clock-only HH:MM calculation,
// this naturally crosses midnight and month/year boundaries.
func (e Event) End() time.Time {
	return e.Start.Add(e.Duration)
}

// Valid reports whether the event has the minimum fields needed for an EPG
// entry. Cancellation records are allowed to omit timing details.
func (e Event) Valid() bool {
	if e.Cancelled {
		return true
	}
	return !e.Start.IsZero() && e.Duration >= 0
}

// NormalizeVersion reduces an EIT version number to its five-bit range.
func NormalizeVersion(v uint8) uint8 {
	return v & 0x1f
}

func cleanText(s string) string {
	if s == "" {
		return ""
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == 0 || (unicode.IsControl(r) && r != '\n' && r != '\t') {
			return -1
		}
		return r
	}, s))
}

func sortEvents(events []Event) {
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.Service != b.Service {
			return serviceLess(a.Service, b.Service)
		}
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		return a.EventID < b.EventID
	})
}

func serviceLess(a, b Service) bool {
	if a.OriginalNetworkID != b.OriginalNetworkID {
		return a.OriginalNetworkID < b.OriginalNetworkID
	}
	if a.TransportStreamID != b.TransportStreamID {
		return a.TransportStreamID < b.TransportStreamID
	}
	return a.ServiceID < b.ServiceID
}
