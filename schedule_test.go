package trickplay

import (
	"math"
	"testing"
	"time"
)

func TestEightTimesScheduleStaysOnMainTimelineAfterTenMinutes(t *testing.T) {
	const rate = 8.0
	origin := ms(10000)
	duration := 12 * time.Minute
	pattern := []time.Duration{
		ms(1500), ms(2100), ms(1900), ms(3200), ms(1700), ms(2500),
		ms(1800), ms(2900), ms(2200), ms(1600), ms(2700), ms(2000),
	}

	var pts []time.Duration
	var maxGOP time.Duration
	for current, i := time.Duration(0), 0; current < duration; i++ {
		pts = append(pts, origin+current)
		gop := pattern[i%len(pattern)]
		if gop > maxGOP {
			maxGOP = gop
		}
		current += gop
	}

	timeline := mustBuild(t, []Rendition{{
		ID:        "1080p",
		Width:     1920,
		Height:    1080,
		Keyframes: keyframesAt(pts...),
	}}, BuildOptions{Origin: &origin, Duration: duration})

	frames, err := timeline.Schedule(ScheduleOptions{
		Rate:     rate,
		Interval: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	if len(frames) != 360 {
		t.Fatalf("got %d frames, want 360", len(frames))
	}

	maxLag := time.Duration(0)
	for i, frame := range frames {
		wantTarget := time.Duration(i) * 2 * time.Second
		if frame.Target != wantTarget {
			t.Fatalf("frame %d target = %s, want %s", i, frame.Target, wantTarget)
		}
		if frame.Thumbnail.Target != wantTarget {
			t.Fatalf("frame %d thumbnail target = %s, want %s", i, frame.Thumbnail.Target, wantTarget)
		}
		wantPTS := latestAtOrBefore(pts, origin+wantTarget)
		if frame.Thumbnail.PTS != wantPTS {
			t.Fatalf(
				"frame %d selected PTS %s, want real keyframe PTS %s",
				i, frame.Thumbnail.PTS, wantPTS,
			)
		}
		wantMain := wantPTS - origin
		if frame.Thumbnail.MainTime != wantMain {
			t.Fatalf("frame %d main time = %s, want %s", i, frame.Thumbnail.MainTime, wantMain)
		}
		if lag := frame.Thumbnail.Lag(); lag > maxLag {
			maxLag = lag
		}
		if i >= 300 && frame.Thumbnail.Lag() > maxGOP {
			t.Fatalf("frame %d lag %s exceeds GOP bound %s", i, frame.Thumbnail.Lag(), maxGOP)
		}
	}
	if maxLag > maxGOP {
		t.Fatalf("maximum lag = %s, want <= %s", maxLag, maxGOP)
	}
}

func TestEntryScheduleUsesPTSAndMultiplier(t *testing.T) {
	const rate = 8.0
	timeline := mustBuild(t, []Rendition{{
		ID:        "main",
		Width:     1280,
		Height:    720,
		Keyframes: keyframesAt(ms(0), ms(1900), ms(4300), ms(7700)),
	}}, BuildOptions{Duration: ms(10000)})

	frames, err := timeline.Schedule(ScheduleOptions{Rate: rate})
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	if len(frames) != len(timeline.Entries) {
		t.Fatalf("got %d frames, want %d", len(frames), len(timeline.Entries))
	}
	for i, frame := range frames {
		entry := timeline.Entries[i]
		if frame.Target != entry.MainTime {
			t.Errorf("frame %d target = %s, want %s", i, frame.Target, entry.MainTime)
		}
		back, err := MediaDurationFor(frame.WallTime, rate)
		if err != nil {
			t.Fatalf("MediaDurationFor: %v", err)
		}
		if diff := back - entry.MainTime; diff < -2 || diff > 2 {
			t.Errorf("frame %d wall time maps back to %s, want %s", i, back, entry.MainTime)
		}
	}
}

func TestScrubberRecalculatesFromAnchorWithoutAccumulation(t *testing.T) {
	origin := ms(0)
	var pts []time.Duration
	for current := time.Duration(0); current < 12*time.Minute; current += ms(1750) {
		pts = append(pts, current)
	}
	timeline := mustBuild(t, []Rendition{{
		ID:        "main",
		Width:     1920,
		Height:    1080,
		Keyframes: keyframesAt(pts...),
	}}, BuildOptions{Origin: &origin, Duration: 12 * time.Minute})

	scrubber, err := NewScrubber(timeline, 8, 10*time.Minute)
	if err != nil {
		t.Fatalf("NewScrubber: %v", err)
	}
	for _, elapsed := range []time.Duration{
		time.Second,
		2 * time.Second,
		5 * time.Second,
		10 * time.Second,
	} {
		thumbnail, ok := scrubber.SeekWall(elapsed)
		if !ok {
			t.Fatalf("SeekWall(%s) failed", elapsed)
		}
		wantTarget := 10*time.Minute + elapsed*8
		if thumbnail.Target != wantTarget {
			t.Fatalf("SeekWall(%s) target = %s, want %s", elapsed, thumbnail.Target, wantTarget)
		}
		wantPTS := latestAtOrBefore(pts, wantTarget)
		if thumbnail.MainTime != wantPTS {
			t.Fatalf("SeekWall(%s) main time = %s, want %s", elapsed, thumbnail.MainTime, wantPTS)
		}
	}
}

func TestScheduleRejectsInvalidRateAndInterval(t *testing.T) {
	timeline := mustBuild(t, []Rendition{{
		ID:        "main",
		Width:     1280,
		Height:    720,
		Keyframes: keyframesAt(0, time.Second),
	}}, BuildOptions{Duration: 2 * time.Second})

	for _, rate := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if _, err := timeline.Schedule(ScheduleOptions{Rate: rate}); err == nil {
			t.Errorf("Schedule accepted rate %v", rate)
		}
	}
	if _, err := timeline.Schedule(ScheduleOptions{
		Rate:     1,
		Interval: -time.Second,
	}); err == nil {
		t.Error("Schedule accepted a negative interval")
	}
}

func latestAtOrBefore(pts []time.Duration, target time.Duration) time.Duration {
	var latest time.Duration
	for _, value := range pts {
		if value > target {
			break
		}
		latest = value
	}
	return latest
}
