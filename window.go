// Package livewindow tracks the sliding media window of a live stream and
// classifies whether media sequences referenced by subtitles, chapters, or
// client resume requests are still resolvable, have aged out of the window,
// or are genuinely missing.
package livewindow

import "fmt"

// Status classifies a single media sequence relative to the sliding window.
type Status int

const (
	// StatusResolvable means the sequence is inside the window and present.
	StatusResolvable Status = iota
	// StatusAgedOut means the sequence was published but has been evicted
	// as the window slid forward. It must not be requested again.
	StatusAgedOut
	// StatusMissing means the sequence should exist inside the window but
	// is absent (a gap). This is a data error, not normal aging.
	StatusMissing
	// StatusNotYetAvailable means the sequence is beyond the live edge.
	StatusNotYetAvailable
)

func (s Status) String() string {
	switch s {
	case StatusResolvable:
		return "resolvable"
	case StatusAgedOut:
		return "aged-out"
	case StatusMissing:
		return "missing"
	case StatusNotYetAvailable:
		return "not-yet-available"
	}
	return "unknown"
}

// Window is the sliding availability window over media sequences.
// The zero value is an empty, unpublished window.
type Window struct {
	first   uint64          // oldest sequence still available
	next    uint64          // one past the newest published sequence
	maxSeen uint64          // highest sequence ever published
	missing map[uint64]bool // sequences inside [first, next) known absent
	started bool
}

// NewWindow returns an empty window.
func NewWindow() *Window {
	return &Window{missing: make(map[uint64]bool)}
}

// Publish records that the segment with the given media sequence exists.
func (w *Window) Publish(seq uint64) {
	if !w.started {
		w.started = true
		w.first = seq
		w.next = seq + 1
		w.maxSeen = seq
		return
	}
	if seq+1 > w.next {
		w.next = seq + 1
	}
	if seq > w.maxSeen {
		w.maxSeen = seq
	}
	delete(w.missing, seq)
}

// EvictBelow slides the window forward, discarding everything below seq.
func (w *Window) EvictBelow(seq uint64) {
	if !w.started || seq <= w.first {
		return
	}
	if seq > w.next {
		seq = w.next
	}
	for s := w.first; s < seq; s++ {
		delete(w.missing, s)
	}
	w.first = seq
}

// MarkMissing declares a gap: seq lies inside the window but does not exist.
func (w *Window) MarkMissing(seq uint64) {
	if !w.started || seq < w.first || seq >= w.next {
		return
	}
	w.missing[seq] = true
}

// StatusOf classifies a media sequence against the current window.
func (w *Window) StatusOf(seq uint64) Status {
	if !w.started || seq >= w.next {
		return StatusNotYetAvailable
	}
	if seq < w.first {
		return StatusAgedOut
	}
	if w.missing[seq] {
		return StatusMissing
	}
	return StatusResolvable
}

// Bounds returns the oldest available sequence and one past the newest.
// ok is false when nothing has been published yet.
func (w *Window) Bounds() (first, next uint64, ok bool) {
	return w.first, w.next, w.started
}

// NextResolvable returns the smallest resolvable sequence >= seq, or an
// error if no such sequence exists in the window.
func (w *Window) NextResolvable(seq uint64) (uint64, error) {
	if !w.started {
		return 0, fmt.Errorf("livewindow: window is empty")
	}
	if seq < w.first {
		seq = w.first
	}
	for s := seq; s < w.next; s++ {
		if !w.missing[s] {
			return s, nil
		}
	}
	return 0, fmt.Errorf("livewindow: no resolvable sequence at or after %d", seq)
}
