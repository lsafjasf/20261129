package dvbepg

import (
	"sort"
	"sync"
	"time"
)

// ChangeKind describes what happened when an event was merged.
type ChangeKind string

const (
	ChangeAdded     ChangeKind = "added"
	ChangeUpdated   ChangeKind = "updated"
	ChangeMerged    ChangeKind = "merged"
	ChangeCancelled ChangeKind = "cancelled"
	ChangeStale     ChangeKind = "stale"
	ChangeUnchanged ChangeKind = "unchanged"
	ChangeRejected  ChangeKind = "rejected"
)

// Change is the result of applying one event revision.
type Change struct {
	Kind     ChangeKind
	Event    Event
	Previous *Event
}

// Snapshot is a complete EIT schedule view for one service and section
// version. Replaying an older snapshot never resurrects newer events.
type Snapshot struct {
	Service Service
	Version uint8
	Events  []Event
}

// Merger keeps the latest known revision of every service/event_id pair.
// Its zero value is ready to use.
type Merger struct {
	mu        sync.Mutex
	records   map[EventKey]Event
	snapshots map[Service]snapshotVersion
}

type snapshotVersion struct {
	version uint8
	seen    bool
}

// NewMerger returns an empty merger.
func NewMerger() *Merger {
	return &Merger{
		records:   make(map[EventKey]Event),
		snapshots: make(map[Service]snapshotVersion),
	}
}

// Apply merges one EIT event. Duplicate revisions of the same event are merged;
// a newer version replaces it. A cancellation is retained as a tombstone so a
// later retransmission of an older version cannot make the event visible again.
func (m *Merger) Apply(incoming Event) Change {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()
	return m.applyLocked(incoming)
}

// ApplyAll merges events in input order and returns one result per input event.
func (m *Merger) ApplyAll(events []Event) []Change {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()

	changes := make([]Change, 0, len(events))
	for _, event := range events {
		changes = append(changes, m.applyLocked(event))
	}
	return changes
}

// ApplySnapshot merges a complete schedule snapshot and cancels active events
// that disappeared in a newer (or repeated) section version. Events carrying a
// version newer than the snapshot are kept.
func (m *Merger) ApplySnapshot(snapshot Snapshot) []Change {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()

	snapshot.Version = NormalizeVersion(snapshot.Version)

	previous, exists := m.snapshots[snapshot.Service]
	if exists && versionDelta(snapshot.Version, previous.version) >= versionHalf {
		return nil
	}

	present := make(map[uint16]struct{}, len(snapshot.Events))
	changes := make([]Change, 0, len(snapshot.Events))
	for _, event := range snapshot.Events {
		if event.Service == (Service{}) {
			event.Service = snapshot.Service
		}
		if event.Service != snapshot.Service {
			changes = append(changes, Change{Kind: ChangeRejected, Event: event})
			continue
		}
		event.Version = snapshot.Version
		present[event.EventID] = struct{}{}
		changes = append(changes, m.applyLocked(event))
	}

	missing := make([]uint16, 0)
	for key := range m.records {
		if key.Service == snapshot.Service {
			if _, ok := present[key.EventID]; !ok {
				missing = append(missing, key.EventID)
			}
		}
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
	for _, eventID := range missing {
		key := EventKey{Service: snapshot.Service, EventID: eventID}
		event := m.records[key]
		if isNewerVersion(event.Version, snapshot.Version) {
			continue
		}
		if event.Cancelled {
			continue
		}
		previousEvent := event
		event.Version = snapshot.Version
		event.Cancelled = true
		m.records[key] = event
		changes = append(changes, Change{
			Kind:     ChangeCancelled,
			Event:    event,
			Previous: &previousEvent,
		})
	}

	m.snapshots[snapshot.Service] = snapshotVersion{
		version: snapshot.Version,
		seen:    true,
	}
	return changes
}

// Lookup returns the current record, including a cancellation tombstone.
func (m *Merger) Lookup(service Service, eventID uint16) (Event, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()
	event, ok := m.records[EventKey{Service: service, EventID: eventID}]
	return event, ok
}

// Events returns non-cancelled events sorted by service, start time, then
// event id. The returned slice is a copy.
func (m *Merger) Events() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()

	events := make([]Event, 0, len(m.records))
	for _, event := range m.records {
		if !event.Cancelled {
			events = append(events, event)
		}
	}
	sortEvents(events)
	return events
}

// AllEvents includes cancellation tombstones. It is primarily useful for
// persistence and diagnostics.
func (m *Merger) AllEvents() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()

	events := make([]Event, 0, len(m.records))
	for _, event := range m.records {
		events = append(events, event)
	}
	sortEvents(events)
	return events
}

// PurgeCancelled removes old tombstones. Normally they should be retained until
// the EIT version is no longer expected to be retransmitted.
func (m *Merger) PurgeCancelled() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()

	removed := 0
	for key, event := range m.records {
		if event.Cancelled {
			delete(m.records, key)
			removed++
		}
	}
	return removed
}

// Merge merges a set of EIT events and returns only active entries. Repeated
// records of the same service/event_id/version never contribute their duration
// twice.
func Merge(events []Event) []Event {
	merger := NewMerger()
	merger.ApplyAll(events)
	return merger.Events()
}

// MergeEvents is an alias for Merge.
func MergeEvents(events []Event) []Event {
	return Merge(events)
}

func (m *Merger) ensure() {
	if m.records == nil {
		m.records = make(map[EventKey]Event)
	}
	if m.snapshots == nil {
		m.snapshots = make(map[Service]snapshotVersion)
	}
}

func (m *Merger) applyLocked(incoming Event) Change {
	incoming.Version = NormalizeVersion(incoming.Version)
	incoming.Title = cleanText(incoming.Title)
	incoming.ShortText = cleanText(incoming.ShortText)
	incoming.Extended = cleanText(incoming.Extended)

	if !incoming.Valid() {
		return Change{Kind: ChangeRejected, Event: incoming}
	}

	key := incoming.Key()
	current, exists := m.records[key]
	if !exists {
		m.records[key] = incoming
		kind := ChangeAdded
		if incoming.Cancelled {
			kind = ChangeCancelled
		}
		return Change{Kind: kind, Event: incoming}
	}

	previous := current
	switch {
	case incoming.Version == current.Version:
		if incoming.Cancelled {
			if current.Cancelled {
				return Change{Kind: ChangeUnchanged, Event: current, Previous: &previous}
			}
			current.Version = incoming.Version
			current.Cancelled = true
			m.records[key] = current
			return Change{Kind: ChangeCancelled, Event: current, Previous: &previous}
		}
		if current.Cancelled {
			return Change{Kind: ChangeStale, Event: incoming, Previous: &previous}
		}
		merged, changed := mergeDuplicate(current, incoming)
		m.records[key] = merged
		if !changed {
			return Change{Kind: ChangeUnchanged, Event: merged, Previous: &previous}
		}
		return Change{Kind: ChangeMerged, Event: merged, Previous: &previous}
	case isNewerVersion(incoming.Version, current.Version):
		if incoming.Cancelled {
			cancelled := mergeCancellation(current, incoming)
			m.records[key] = cancelled
			return Change{Kind: ChangeCancelled, Event: cancelled, Previous: &previous}
		}
		m.records[key] = incoming
		return Change{Kind: ChangeUpdated, Event: incoming, Previous: &previous}
	default:
		return Change{Kind: ChangeStale, Event: incoming, Previous: &previous}
	}
}

func mergeCancellation(current, cancellation Event) Event {
	cancelled := current
	cancelled.Version = cancellation.Version
	cancelled.Cancelled = true
	if !cancellation.Start.IsZero() {
		cancelled.Start = cancellation.Start
	}
	if cancellation.Duration > 0 {
		cancelled.Duration = cancellation.Duration
	}
	if cancellation.Title != "" {
		cancelled.Title = cancellation.Title
	}
	if cancellation.ShortText != "" {
		cancelled.ShortText = cancellation.ShortText
	}
	if cancellation.Extended != "" {
		cancelled.Extended = cancellation.Extended
	}
	if cancellation.Running != RunningUndefined {
		cancelled.Running = cancellation.Running
	}
	if cancellation.Scrambled {
		cancelled.Scrambled = true
	}
	return cancelled
}

func mergeDuplicate(current, incoming Event) (Event, bool) {
	changed := false
	if current.Start.IsZero() && !incoming.Start.IsZero() {
		current.Start = incoming.Start
		changed = true
	}
	if current.Duration <= 0 && incoming.Duration > 0 {
		current.Duration = incoming.Duration
		changed = true
	}
	if current.Title == "" && incoming.Title != "" {
		current.Title = incoming.Title
		changed = true
	}
	if current.ShortText == "" && incoming.ShortText != "" {
		current.ShortText = incoming.ShortText
		changed = true
	}
	if current.Extended == "" && incoming.Extended != "" {
		current.Extended = incoming.Extended
		changed = true
	}
	if current.Running == RunningUndefined && incoming.Running != RunningUndefined {
		current.Running = incoming.Running
		changed = true
	}
	if !current.Scrambled && incoming.Scrambled {
		current.Scrambled = true
		changed = true
	}
	return current, changed
}

const versionHalf uint8 = 16

func versionDelta(incoming, current uint8) uint8 {
	return (NormalizeVersion(incoming) - NormalizeVersion(current)) & 0x1f
}

func isNewerVersion(incoming, current uint8) bool {
	delta := versionDelta(incoming, current)
	return delta > 0 && delta < versionHalf
}

// Overlap reports whether two events overlap. Touching endpoints do not count.
// It uses absolute times, so events crossing local midnight are handled
// correctly.
func Overlap(a, b Event) bool {
	if a.Duration <= 0 || b.Duration <= 0 {
		return false
	}
	return a.Start.Before(b.End()) && b.Start.Before(a.End())
}

// CrossesMidnight reports whether the event's content includes a local calendar
// day boundary. An event that ends exactly at midnight is not considered to
// cross into the next day.
func CrossesMidnight(event Event, location *time.Location) bool {
	if event.Duration <= 0 {
		return false
	}
	if location == nil {
		location = time.UTC
	}
	start := event.Start.In(location)
	last := event.End().Add(-time.Nanosecond).In(location)
	startYear, startMonth, startDay := start.Date()
	endYear, endMonth, endDay := last.Date()
	return startYear != endYear || startMonth != endMonth || startDay != endDay
}
