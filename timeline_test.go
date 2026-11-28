package trickplay

import (
	"testing"
	"time"
)

func ms(value int64) time.Duration {
	return time.Duration(value) * time.Millisecond
}

func TestBuildUsesActualPTSForNonUniformGOPs(t *testing.T) {
	timeline := mustBuild(t, []Rendition{{
		ID:        "main",
		Width:     1920,
		Height:    1080,
		Keyframes: keyframesAt(ms(0), ms(1500), ms(4100), ms(4700), ms(9000)),
	}}, BuildOptions{Duration: ms(10000)})

	wantEnds := []time.Duration{ms(1500), ms(4100), ms(4700), ms(9000), ms(10000)}
	if len(timeline.Entries) != len(wantEnds) {
		t.Fatalf("got %d entries, want %d", len(timeline.Entries), len(wantEnds))
	}
	for i, want := range wantEnds {
		if got := timeline.Entries[i].EndTime; got != want {
			t.Errorf("entry %d EndTime = %s, want %s", i, got, want)
		}
	}

	thumbnail, ok := timeline.At(ms(3000), Resolution{})
	if !ok {
		t.Fatal("At(3s) failed")
	}
	if thumbnail.MainTime != ms(1500) || thumbnail.PTS != ms(1500) {
		t.Fatalf("At(3s) selected %s, want 1.5s", thumbnail.MainTime)
	}
	if thumbnail.Lag() != ms(1500) {
		t.Fatalf("lag = %s, want 1.5s", thumbnail.Lag())
	}
}

func TestBuildSortsDecodeOrderByPTS(t *testing.T) {
	timeline := mustBuild(t, []Rendition{{
		ID:     "bframes",
		Width:  1280,
		Height: 720,
		Keyframes: []Keyframe{
			{PTS: ms(4000), DTS: ms(3000)},
			{PTS: ms(0), DTS: ms(0)},
			{PTS: ms(8000), DTS: ms(6000)},
			{PTS: ms(2000), DTS: ms(1000)},
		},
	}}, BuildOptions{Duration: ms(10000)})

	wantTimes := []time.Duration{ms(0), ms(2000), ms(4000), ms(8000)}
	for i, entry := range timeline.Entries {
		want := wantTimes[i]
		if entry.MainTime != want {
			t.Errorf("entry %d MainTime = %s, want %s", i, entry.MainTime, want)
		}
	}
	if timeline.Entries[0].Variants[0].DTS != 0 {
		t.Errorf("entry 0 lost its DTS: %s", timeline.Entries[0].Variants[0].DTS)
	}
}

func TestResolutionSwitchKeepsMainTimelinePosition(t *testing.T) {
	timeline := mustBuild(t, []Rendition{
		{
			ID:        "1080p",
			Width:     1920,
			Height:    1080,
			Keyframes: keyframesAt(ms(0), ms(4000), ms(8000), ms(12000), ms(16000), ms(20000)),
		},
		{
			ID:        "720p",
			Width:     1280,
			Height:    720,
			Keyframes: keyframesAt(ms(0), ms(2000), ms(6000), ms(10000), ms(14000), ms(18000), ms(20000)),
		},
		{
			ID:        "480p",
			Width:     854,
			Height:    480,
			Keyframes: keyframesAt(ms(0), ms(2000), ms(4000), ms(6000), ms(8000), ms(10000), ms(12000), ms(14000), ms(16000), ms(18000), ms(20000)),
		},
	}, BuildOptions{Duration: ms(22000)})

	preferred := Resolution{Width: 1280, Height: 720}
	thumbnail, ok := timeline.At(ms(0), preferred)
	if !ok || thumbnail.RenditionID != "720p" || thumbnail.MainTime != 0 {
		t.Fatalf("At(0) = %+v, ok=%v; want 720p at 0", thumbnail, ok)
	}
	thumbnail, ok = timeline.At(ms(6000), preferred)
	if !ok || thumbnail.RenditionID != "720p" || thumbnail.MainTime != ms(6000) {
		t.Fatalf("At(6s) = %+v, ok=%v; want 720p at 6s", thumbnail, ok)
	}

	// 720p has no keyframe at 4s. The selected 480p frame must retain the
	// exact 4s main-timeline position rather than resetting or drifting.
	thumbnail, ok = timeline.At(ms(5000), preferred)
	if !ok || thumbnail.RenditionID != "480p" || thumbnail.MainTime != ms(4000) {
		t.Fatalf("At(5s) = %+v, ok=%v; want 480p at 4s", thumbnail, ok)
	}

	entry := timeline.Entries[0]
	if len(entry.Variants) != 3 {
		t.Fatalf("entry at zero has %d variants, want 3", len(entry.Variants))
	}
}

func TestMergeWindowKeepsSameRenditionKeyframesDistinct(t *testing.T) {
	timeline := mustBuild(t, []Rendition{
		{
			ID:        "a",
			Width:     1920,
			Height:    1080,
			Keyframes: keyframesAt(ms(1000), ms(1050)),
		},
		{
			ID:        "b",
			Width:     1280,
			Height:    720,
			Keyframes: keyframesAt(ms(1005)),
		},
	}, BuildOptions{Duration: ms(2000), MergeWindow: ms(10)})

	if len(timeline.Entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(timeline.Entries))
	}
	if len(timeline.Entries[0].Variants) != 2 {
		t.Errorf("first entry has %d variants, want 2", len(timeline.Entries[0].Variants))
	}
	if timeline.Entries[1].MainTime != ms(50) {
		t.Errorf("second entry starts at %s, want 50ms relative to origin", timeline.Entries[1].MainTime)
	}
}

func TestBuildNormalizesOrigin(t *testing.T) {
	origin := ms(90000)
	timeline := mustBuild(t, []Rendition{{
		ID:        "main",
		Width:     1280,
		Height:    720,
		Keyframes: keyframesAt(ms(93000), ms(97000), ms(101000)),
	}}, BuildOptions{Origin: &origin, Duration: ms(12000)})

	thumbnail, ok := timeline.At(ms(5000), Resolution{})
	if !ok || thumbnail.MainTime != ms(3000) {
		t.Fatalf("At(5s) = %+v, ok=%v; want main time 3s", thumbnail, ok)
	}
	if thumbnail.PTS != ms(93000) {
		t.Fatalf("raw PTS = %s, want 93s", thumbnail.PTS)
	}
}

func mustBuild(t *testing.T, renditions []Rendition, opts BuildOptions) *Timeline {
	t.Helper()
	timeline, err := Build(renditions, opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return timeline
}

func keyframesAt(pts ...time.Duration) []Keyframe {
	frames := make([]Keyframe, len(pts))
	for i, value := range pts {
		frames[i] = Keyframe{PTS: value, DTS: value}
	}
	return frames
}
