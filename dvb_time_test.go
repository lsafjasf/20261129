package dvbepg

import (
	"errors"
	"testing"
	"time"
)

func TestParseDVBStartTimeAndDurationAcrossMidnight(t *testing.T) {
	// 2026-11-28 is MJD 61372.
	startRaw := []byte{0xef, 0xbc, 0x23, 0x30, 0x00}
	durationRaw := []byte{0x01, 0x30, 0x00}

	start, err := ParseDVBStartTime(startRaw)
	if err != nil {
		t.Fatal(err)
	}
	if want := at(2026, time.November, 28, 23, 30); !start.Equal(want) {
		t.Fatalf("start = %v, want %v", start, want)
	}

	duration, err := ParseDVBDuration(durationRaw)
	if err != nil {
		t.Fatal(err)
	}
	if duration != 90*time.Minute {
		t.Fatalf("duration = %v, want 90m", duration)
	}

	event, err := ParseDVBEvent(testService, 70, 2, startRaw, durationRaw)
	if err != nil {
		t.Fatal(err)
	}
	wantEnd := at(2026, time.November, 29, 1, 0)
	if !event.End().Equal(wantEnd) {
		t.Fatalf("end = %v, want %v", event.End(), wantEnd)
	}
	if !CrossesMidnight(event, time.UTC) {
		t.Fatal("parsed event should cross midnight")
	}
}

func TestParseDVBStartTimeRejectsInvalidBCD(t *testing.T) {
	_, err := ParseDVBStartTime([]byte{0xef, 0xbc, 0x2a, 0x00, 0x00})
	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}

func TestParseDVBStartTimeAccepts24HourMidnight(t *testing.T) {
	got, err := ParseDVBStartTime([]byte{0xef, 0xbc, 0x24, 0x00, 0x00})
	if err != nil {
		t.Fatal(err)
	}
	if want := at(2026, time.November, 29, 0, 0); !got.Equal(want) {
		t.Fatalf("time = %v, want %v", got, want)
	}
}

func TestParseDVBDurationRejectsBadMinute(t *testing.T) {
	_, err := ParseDVBDuration([]byte{0x01, 0x60, 0x00})
	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}
