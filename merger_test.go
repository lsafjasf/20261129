package dvbepg

import (
	"testing"
	"time"
)

var (
	testService  = Service{OriginalNetworkID: 1, TransportStreamID: 2, ServiceID: 3}
	otherService = Service{OriginalNetworkID: 1, TransportStreamID: 2, ServiceID: 4}
)

func at(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
}

func TestMergeDuplicateDoesNotAddDuration(t *testing.T) {
	start := at(2026, time.November, 28, 23, 30)
	first := Event{
		Service:  testService,
		EventID:  100,
		Version:  7,
		Start:    start,
		Duration: 90 * time.Minute,
		Title:    "Late Movie",
	}
	duplicate := first
	duplicate.Extended = "A film that runs past midnight"

	got := Merge([]Event{first, duplicate})
	if len(got) != 1 {
		t.Fatalf("got %d events, want 1", len(got))
	}
	if got[0].Duration != 90*time.Minute {
		t.Fatalf("duration = %v, want 90m (duplicate must not be summed)", got[0].Duration)
	}
	wantEnd := at(2026, time.November, 29, 1, 0)
	if !got[0].End().Equal(wantEnd) {
		t.Fatalf("end = %v, want %v", got[0].End(), wantEnd)
	}
	if got[0].Extended == "" {
		t.Fatal("metadata from duplicate revision was not merged")
	}
	if !CrossesMidnight(got[0], time.UTC) {
		t.Fatal("event should cross the UTC midnight boundary")
	}
}

func TestMergeIdentityIsNotTitle(t *testing.T) {
	events := []Event{
		{
			Service: testService, EventID: 10, Version: 1,
			Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
			Title: "News",
		},
		{
			Service: testService, EventID: 11, Version: 1,
			Start: at(2026, time.November, 28, 22, 0), Duration: time.Hour,
			Title: "News",
		},
		{
			Service: otherService, EventID: 10, Version: 1,
			Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
			Title: "News",
		},
	}

	got := Merge(events)
	if len(got) != 3 {
		t.Fatalf("got %d events, want 3: same title or id on another service must not be merged", len(got))
	}
}

func TestNewerVersionReplacesEventAndStaleVersionIsIgnored(t *testing.T) {
	merger := NewMerger()
	old := Event{
		Service: testService, EventID: 20, Version: 3,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "Old title",
	}
	updated := Event{
		Service: testService, EventID: 20, Version: 4,
		Start: at(2026, time.November, 28, 21, 0), Duration: 2 * time.Hour,
		Title: "New title",
	}

	merger.Apply(old)
	change := merger.Apply(updated)
	if change.Kind != ChangeUpdated {
		t.Fatalf("change = %q, want %q", change.Kind, ChangeUpdated)
	}
	if change.Previous == nil || change.Previous.Title != "Old title" {
		t.Fatal("update did not report the replaced revision")
	}

	stale := merger.Apply(old)
	if stale.Kind != ChangeStale {
		t.Fatalf("stale change = %q, want %q", stale.Kind, ChangeStale)
	}

	got := merger.Events()
	if len(got) != 1 || got[0].Title != "New title" || got[0].Duration != 2*time.Hour {
		t.Fatalf("unexpected event after update: %+v", got)
	}
}

func TestVersionWrap(t *testing.T) {
	merger := NewMerger()
	merger.Apply(Event{
		Service: testService, EventID: 30, Version: 31,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "Before wrap",
	})
	change := merger.Apply(Event{
		Service: testService, EventID: 30, Version: 0,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "After wrap",
	})
	if change.Kind != ChangeUpdated {
		t.Fatalf("change = %q, want %q", change.Kind, ChangeUpdated)
	}
	if got := merger.Events(); len(got) != 1 || got[0].Title != "After wrap" {
		t.Fatalf("version 0 did not replace version 31: %+v", got)
	}
}

func TestCancellationTombstoneAndRestore(t *testing.T) {
	merger := NewMerger()
	base := Event{
		Service: testService, EventID: 40, Version: 8,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "To be cancelled",
	}
	merger.Apply(base)

	cancelled := base
	cancelled.Cancelled = true
	change := merger.Apply(cancelled)
	if change.Kind != ChangeCancelled {
		t.Fatalf("same-version cancellation = %q, want %q", change.Kind, ChangeCancelled)
	}
	if len(merger.Events()) != 0 {
		t.Fatal("cancelled event is still visible")
	}
	if event, ok := merger.Lookup(testService, 40); !ok || !event.Cancelled {
		t.Fatal("cancellation tombstone was not retained")
	}
	if stale := merger.Apply(base); stale.Kind != ChangeStale {
		t.Fatalf("old retransmission after cancellation = %q, want %q", stale.Kind, ChangeStale)
	}

	restored := base
	restored.Version = 9
	change = merger.Apply(restored)
	if change.Kind != ChangeUpdated {
		t.Fatalf("restoring update = %q, want %q", change.Kind, ChangeUpdated)
	}
	if got := merger.Events(); len(got) != 1 || got[0].Title != "To be cancelled" {
		t.Fatalf("newer version did not restore event: %+v", got)
	}
}

func TestNewerCancellationKeepsLastKnownEventDetails(t *testing.T) {
	merger := NewMerger()
	base := Event{
		Service: testService, EventID: 41, Version: 8,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "Cancelled show",
	}
	merger.Apply(base)
	merger.Apply(Event{
		Service: testService, EventID: 41, Version: 9, Cancelled: true,
	})

	event, ok := merger.Lookup(testService, 41)
	if !ok || !event.Cancelled {
		t.Fatal("newer cancellation was not stored")
	}
	if event.Version != 9 || !event.Start.Equal(base.Start) || event.Duration != base.Duration || event.Title != base.Title {
		t.Fatalf("cancellation lost last known details: %+v", event)
	}
}

func TestSnapshotCancelsMissingEventButNotNewerEvent(t *testing.T) {
	merger := NewMerger()
	eventA := Event{
		Service: testService, EventID: 50,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "A",
	}
	eventB := Event{
		Service: testService, EventID: 51,
		Start: at(2026, time.November, 28, 21, 0), Duration: time.Hour,
		Title: "B",
	}
	merger.ApplySnapshot(Snapshot{Service: testService, Version: 1, Events: []Event{eventA, eventB}})

	eventA.Version = 2
	eventA.Title = "A updated"
	changes := merger.ApplySnapshot(Snapshot{Service: testService, Version: 2, Events: []Event{eventA}})
	if len(changes) != 2 {
		t.Fatalf("got %d changes, want event update and cancellation", len(changes))
	}

	events := merger.Events()
	if len(events) != 1 || events[0].EventID != 50 || events[0].Title != "A updated" {
		t.Fatalf("unexpected active events: %+v", events)
	}
	if event, ok := merger.Lookup(testService, 51); !ok || !event.Cancelled || event.Version != 2 {
		t.Fatalf("missing event was not tombstoned at snapshot version: %+v", event)
	}

	// A retransmitted old snapshot must not resurrect B.
	if changes := merger.ApplySnapshot(Snapshot{Service: testService, Version: 1, Events: []Event{eventA, eventB}}); len(changes) != 0 {
		t.Fatalf("stale snapshot produced %d changes", len(changes))
	}
	if len(merger.Events()) != 1 {
		t.Fatalf("stale snapshot resurrected events: %+v", merger.Events())
	}
}

func TestSnapshotKeepsEventFromNewerVersion(t *testing.T) {
	merger := NewMerger()
	newer := Event{
		Service: testService, EventID: 60, Version: 3,
		Start: at(2026, time.November, 28, 20, 0), Duration: time.Hour,
		Title: "Already updated",
	}
	merger.Apply(newer)
	merger.ApplySnapshot(Snapshot{Service: testService, Version: 2})

	if got := merger.Events(); len(got) != 1 || got[0].Version != 3 {
		t.Fatalf("newer event was cancelled by older snapshot: %+v", got)
	}
}

func TestOverlapAcrossMidnight(t *testing.T) {
	late := Event{
		Start: at(2026, time.November, 28, 23, 30), Duration: 2 * time.Hour,
	}
	nextDay := Event{
		Start: at(2026, time.November, 29, 0, 30), Duration: time.Hour,
	}
	if !Overlap(late, nextDay) {
		t.Fatal("events spanning midnight should overlap")
	}

	exactlyMidnight := Event{
		Start: at(2026, time.November, 28, 23, 0), Duration: time.Hour,
	}
	if CrossesMidnight(exactlyMidnight, time.UTC) {
		t.Fatal("an event ending exactly at midnight does not cross it")
	}
}
