package emsg

import (
	"errors"
	"testing"
)

func TestSchedulerUsesMediaClockAndEndsAcrossSegments(t *testing.T) {
	scheduler := NewScheduler()
	event := testEvent("urn:mpeg:dash:event:2012", "subtitle", 1000, 10000, 5000, 9)

	if !scheduler.Add(event) {
		t.Fatal("first event was not accepted")
	}
	if scheduler.Add(event) {
		t.Fatal("duplicate event was accepted")
	}
	if signals := scheduler.Advance(media(9, 1)); len(signals) != 0 {
		t.Fatalf("event fired before its media time: %+v", signals)
	}
	if scheduler.Add(event) {
		t.Fatal("event repeated in a later segment was accepted")
	}

	signals := scheduler.Advance(media(10, 1))
	if len(signals) != 1 || signals[0].Action != ActionStart || signals[0].Late {
		t.Fatalf("start signals = %+v", signals)
	}
	if active := scheduler.Active(); len(active) != 1 || active[0].ID != event.ID {
		t.Fatalf("active = %+v", active)
	}

	if signals := scheduler.Advance(media(12, 1)); len(signals) != 0 {
		t.Fatalf("interval fired again inside its duration: %+v", signals)
	}
	if scheduler.Add(event) {
		t.Fatal("duplicate interval was accepted while active")
	}

	signals = scheduler.Advance(media(15, 1))
	if len(signals) != 1 || signals[0].Action != ActionEnd || signals[0].Late {
		t.Fatalf("end signals = %+v", signals)
	}
	if active := scheduler.Active(); len(active) != 0 {
		t.Fatalf("event still active: %+v", active)
	}

	if scheduler.Add(event) {
		t.Fatal("duplicate interval was accepted after it ended")
	}
	if signals := scheduler.Advance(media(30, 1)); len(signals) != 0 {
		t.Fatalf("late duplicate fired again: %+v", signals)
	}
}

func TestSchedulerLateEventEmitsEachTransitionOnce(t *testing.T) {
	scheduler := NewScheduler()
	event := testEvent("urn:scte:scte35:2014:xml+bin", "ad", 90000, 900000, 900000, 42)

	if !scheduler.Add(event) {
		t.Fatal("event was not accepted")
	}
	if scheduler.Add(event) {
		t.Fatal("duplicate event was accepted")
	}

	signals := scheduler.Advance(media(25, 1))
	if len(signals) != 2 {
		t.Fatalf("got %d signals, want start and end: %+v", len(signals), signals)
	}
	if signals[0].Action != ActionStart || signals[1].Action != ActionEnd {
		t.Fatalf("signal order = %+v", signals)
	}
	for _, signal := range signals {
		if !signal.Late {
			t.Fatalf("signal not marked late: %+v", signal)
		}
	}
	if scheduler.Add(event) {
		t.Fatal("late duplicate was accepted")
	}
	if signals := scheduler.Advance(media(30, 1)); len(signals) != 0 {
		t.Fatalf("late client retriggered event: %+v", signals)
	}
}

func TestSchedulerDedupesEquivalentTimescales(t *testing.T) {
	scheduler := NewScheduler()
	a := testEvent("scheme", "value", 90000, 900000, 180000, 5)
	b := testEvent("scheme", "value", 1000, 10000, 2000, 5)

	if !scheduler.Add(a) {
		t.Fatal("first representation was rejected")
	}
	if scheduler.Add(b) {
		t.Fatal("same event in a different timescale was not deduplicated")
	}
	signals := scheduler.Advance(media(10, 1))
	if len(signals) != 1 || signals[0].Event.PresentationTime != 900000 {
		t.Fatalf("signals = %+v", signals)
	}
}

func TestSchedulerDedupesNonZeroIDAcrossResegmentation(t *testing.T) {
	scheduler := NewScheduler()
	first := testEvent("scheme", "ad", 1000, 10000, 5000, 77)
	repeated := testEvent("scheme", "ad", 1000, 12000, 5000, 77)

	if !scheduler.Add(first) {
		t.Fatal("first event was rejected")
	}
	if scheduler.Add(repeated) {
		t.Fatal("same nonzero ID was accepted after resegmentation")
	}
	signals := scheduler.Advance(media(20, 1))
	if len(signals) != 2 {
		t.Fatalf("got %d signals, want one start and one end: %+v", len(signals), signals)
	}
}

func TestSchedulerDoesNotMergeAdjacentIntervals(t *testing.T) {
	scheduler := NewScheduler()
	first := testEvent("scheme", "continuous", 1000, 10000, 10000, 0)
	second := testEvent("scheme", "continuous", 1000, 20000, 10000, 0)

	if !scheduler.Add(first) || !scheduler.Add(second) {
		t.Fatal("adjacent intervals were incorrectly deduplicated")
	}
	signals := scheduler.Advance(media(30, 1))
	if len(signals) != 4 {
		t.Fatalf("got %d signals, want four: %+v", len(signals), signals)
	}
	want := []Action{ActionStart, ActionEnd, ActionStart, ActionEnd}
	for i, action := range want {
		if signals[i].Action != action {
			t.Fatalf("signal %d = %s, want %s", i, signals[i].Action, action)
		}
	}
}

func TestSchedulerMonotonicClockAndReset(t *testing.T) {
	scheduler := NewScheduler()
	event := testEvent("scheme", "instant", 1000, 5000, 0, 1)
	if !scheduler.Add(event) {
		t.Fatal("event was not accepted")
	}
	if signals := scheduler.Advance(media(10, 1)); len(signals) != 1 || !signals[0].Late {
		t.Fatalf("first late signal = %+v", signals)
	}
	if signals := scheduler.Advance(media(5, 1)); len(signals) != 0 {
		t.Fatalf("backwards clock replayed event: %+v", signals)
	}

	scheduler.Reset()
	if !scheduler.Add(event) {
		t.Fatal("event was not accepted after reset")
	}
	if signals := scheduler.Advance(media(5, 1)); len(signals) != 1 || signals[0].Late {
		t.Fatalf("reset signal = %+v", signals)
	}
}

func TestSchedulerAddCheckedRejectsOverflow(t *testing.T) {
	scheduler := NewScheduler()
	event := Event{
		Scheme:           "scheme",
		Timescale:        1000,
		PresentationTime: ^uint64(0) - 1,
		Duration:         2,
	}
	added, err := scheduler.AddChecked(event)
	if added || !errors.Is(err, ErrTimeOverflow) {
		t.Fatalf("added=%v err=%v", added, err)
	}
}

func testEvent(scheme, value string, timescale uint32, presentation uint64, duration uint64, id uint32) Event {
	return Event{
		Scheme:           scheme,
		Value:            value,
		Timescale:        timescale,
		PresentationTime: presentation,
		Duration:         duration,
		ID:               id,
		Data:             []byte(value),
		Version:          1,
	}
}

func media(value uint64, timescale uint32) MediaTime {
	return NewMediaTime(value, timescale)
}
