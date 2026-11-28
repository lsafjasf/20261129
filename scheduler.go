package emsg

import (
	"container/heap"
	"sort"
)

// Action describes an event lifecycle transition.
type Action string

const (
	ActionStart Action = "start"
	ActionEnd   Action = "end"
)

// Signal is delivered when the media clock reaches a transition. ScheduledAt
// is the event's true presentation time; At is the clock at which it was
// observed. Late is set when the two differ because the client joined or
// processed a segment late. A late signal is still delivered at most once.
type Signal struct {
	Event       Event
	Action      Action
	ScheduledAt MediaTime
	At          MediaTime
	Late        bool
}

type transitionKind uint8

const (
	transitionEnd transitionKind = iota
	transitionStart
)

type transition struct {
	at    MediaTime
	kind  transitionKind
	entry *scheduledEvent
	seq   uint64
}

type transitionHeap []transition

func (h transitionHeap) Len() int {
	return len(h)
}

func (h transitionHeap) Less(i, j int) bool {
	if order := h[i].at.Compare(h[j].at); order != 0 {
		return order < 0
	}
	if h[i].kind != h[j].kind {
		return h[i].kind < h[j].kind
	}
	return h[i].seq < h[j].seq
}

func (h transitionHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
}

func (h *transitionHeap) Push(value any) {
	*h = append(*h, value.(transition))
}

func (h *transitionHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

type scheduledEvent struct {
	event   Event
	key     string
	start   MediaTime
	end     MediaTime
	hasEnd  bool
	started bool
	ended   bool
	sortKey uint64
}

// Scheduler converts emsg events into media-clock transitions. It never uses
// wall-clock arrival time. Repeated physical boxes with the same logical key
// are ignored, and an interval is closed at start+duration even when the
// closing segment does not contain another copy of the event.
type Scheduler struct {
	now    MediaTime
	hasNow bool
	nextID uint64
	seen   map[string]*scheduledEvent
	active map[string]*scheduledEvent
	queue  transitionHeap
}

// NewScheduler creates an empty event scheduler.
func NewScheduler() *Scheduler {
	return &Scheduler{
		seen:   make(map[string]*scheduledEvent),
		active: make(map[string]*scheduledEvent),
	}
}

// Add queues an event. It returns false for invalid events and for duplicate
// logical events, including duplicates that arrive after the event has ended.
func (s *Scheduler) Add(event Event) bool {
	added, _ := s.AddChecked(event)
	return added
}

// AddChecked is Add with a validation error. A duplicate returns
// added=false and err=nil.
func (s *Scheduler) AddChecked(event Event) (added bool, err error) {
	if s == nil {
		return false, ErrInvalidTimescale
	}
	start := event.Start()
	if !start.Valid() {
		return false, ErrInvalidTimescale
	}
	end, instant, err := event.End()
	if err != nil {
		return false, err
	}
	event = cloneEvent(event)
	key := event.DedupKey()
	if _, exists := s.seen[key]; exists {
		return false, nil
	}
	if s.seen == nil {
		s.seen = make(map[string]*scheduledEvent)
	}
	if s.active == nil {
		s.active = make(map[string]*scheduledEvent)
	}

	entry := &scheduledEvent{
		event:   event,
		key:     key,
		start:   start,
		end:     end,
		hasEnd:  !instant,
		sortKey: s.nextID,
	}
	s.nextID++
	s.seen[key] = entry
	heap.Push(&s.queue, transition{at: start, kind: transitionStart, entry: entry, seq: s.nextID})
	s.nextID++
	if !instant {
		heap.Push(&s.queue, transition{at: end, kind: transitionEnd, entry: entry, seq: s.nextID})
		s.nextID++
	}
	return true, nil
}

// AddAll adds events and returns the number of newly accepted events.
func (s *Scheduler) AddAll(events []Event) int {
	added := 0
	for _, event := range events {
		if s.Add(event) {
			added++
		}
	}
	return added
}

// Advance moves the media clock forward and returns every transition whose
// presentation time is at or before now. The clock is monotonic: an attempt to
// move backwards is ignored, so a delayed or repeated segment cannot replay a
// transition. Use Reset and Advance explicitly to implement a seek.
func (s *Scheduler) Advance(now MediaTime) []Signal {
	if s == nil || !now.Valid() {
		return nil
	}
	if s.hasNow && now.Before(s.now) {
		return nil
	}
	s.now = now
	s.hasNow = true

	var signals []Signal
	for s.queue.Len() > 0 && !s.now.Before(s.queue[0].at) {
		item := heap.Pop(&s.queue).(transition)
		entry := item.entry

		switch item.kind {
		case transitionStart:
			if entry.started || entry.ended {
				continue
			}
			entry.started = true
			if entry.hasEnd {
				if s.active == nil {
					s.active = make(map[string]*scheduledEvent)
				}
				s.active[entry.key] = entry
			}
			signals = append(signals, newSignal(entry.event, ActionStart, item.at, s.now))
		case transitionEnd:
			if !entry.started || entry.ended {
				continue
			}
			entry.ended = true
			delete(s.active, entry.key)
			signals = append(signals, newSignal(entry.event, ActionEnd, item.at, s.now))
		}
	}
	return signals
}

func newSignal(event Event, action Action, scheduledAt, now MediaTime) Signal {
	return Signal{
		Event:       cloneEvent(event),
		Action:      action,
		ScheduledAt: scheduledAt,
		At:          now,
		Late:        now.Compare(scheduledAt) > 0,
	}
}

// Now returns the current media clock.
func (s *Scheduler) Now() (MediaTime, bool) {
	if s == nil {
		return MediaTime{}, false
	}
	return s.now, s.hasNow
}

// Active returns intervals that have started but not yet ended, ordered by
// their media start time. The returned events own copies of their payloads.
func (s *Scheduler) Active() []Event {
	if s == nil || len(s.active) == 0 {
		return nil
	}
	entries := make([]*scheduledEvent, 0, len(s.active))
	for _, entry := range s.active {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if order := entries[i].start.Compare(entries[j].start); order != 0 {
			return order < 0
		}
		return entries[i].sortKey < entries[j].sortKey
	})
	events := make([]Event, 0, len(entries))
	for _, entry := range entries {
		events = append(events, cloneEvent(entry.event))
	}
	return events
}

// Reset clears all deduplication and interval state. It is intended for an
// explicit replay or seek, never for ordinary repeated segment arrival.
func (s *Scheduler) Reset() {
	if s == nil {
		return
	}
	s.now = MediaTime{}
	s.hasNow = false
	s.nextID = 0
	s.seen = make(map[string]*scheduledEvent)
	s.active = make(map[string]*scheduledEvent)
	s.queue = nil
}

func cloneEvent(event Event) Event {
	event.Data = append([]byte(nil), event.Data...)
	return event
}
