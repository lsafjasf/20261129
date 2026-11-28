package dash

import "testing"

func buildMappedTimeline(t *testing.T) Timeline {
	t.Helper()
	in := []InputPeriod{
		{
			ID: "p0", Order: 0, Start: sec(0), Duration: sec(10),
			Sets: []AdaptationSet{
				{ContentType: "audio", Role: "main", Lang: "en", Timescale: 48000, PTO: NewRat(1000, 48000), Fingerprint: "aac-1"},
				{ContentType: "video", Role: "main", Timescale: 90000, PTO: NewRat(0, 90000), Fingerprint: "h264-1"},
			},
		},
		{
			ID: "p1", Order: 1, Start: sec(10), Duration: sec(10),
			Sets: []AdaptationSet{
				{ContentType: "audio", Role: "main", Lang: "en", Timescale: 48000, PTO: NewRat(500, 48000), Fingerprint: "aac-2"},
			},
		},
	}
	tl, err := Normalize(in, Config{TimelineTimescale: 90000})
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

func TestPresentationPeriodRoundTrip(t *testing.T) {
	tl := buildMappedTimeline(t)
	m := NewMapping(tl)
	p, periodTime, err := m.PresentationToPeriod(sec(12))
	if err != nil {
		t.Fatal(err)
	}
	if p.UID != 1 {
		t.Fatalf("uid=%d want 1", p.UID)
	}
	if periodTime.Cmp(sec(2)) != 0 {
		t.Fatalf("period time=%v want 2s", periodTime)
	}
	back, err := m.PeriodToPresentation(1, periodTime)
	if err != nil {
		t.Fatal(err)
	}
	if back.Cmp(sec(12)) != 0 {
		t.Fatalf("round trip=%v want 12s", back)
	}
}

func TestPresentationToMediaAppliesPTO(t *testing.T) {
	tl := buildMappedTimeline(t)
	m := NewMapping(tl)

	// At presentation t=2s inside p0, period time is 2s; media time adds the
	// 1000-tick presentationTimeOffset.
	_, _, media, err := m.PresentationToMedia(sec(2), "audio", "main", "en")
	if err != nil {
		t.Fatal(err)
	}
	wantTicks := int64(2*48000 + 1000)
	if media.Cmp(NewRat(wantTicks, 48000)) != 0 {
		t.Fatalf("media=%v want %d/48000", media, wantTicks)
	}

	// Inverse must land exactly back on the presentation time.
	back, err := m.MediaToPresentation(0, "audio", "main", "en", media)
	if err != nil {
		t.Fatal(err)
	}
	if back.Cmp(sec(2)) != 0 {
		t.Fatalf("inverse=%v want 2s", back)
	}
}

func TestMediaMappingAcrossPeriodBoundary(t *testing.T) {
	tl := buildMappedTimeline(t)
	m := NewMapping(tl)

	// First sample of p1 has media time = PTO (500 ticks) and must map to the
	// shared presentation boundary at 10s, not restart at zero.
	first := NewRat(500, 48000)
	pres, err := m.MediaToPresentation(1, "audio", "main", "en", first)
	if err != nil {
		t.Fatal(err)
	}
	if pres.Cmp(sec(10)) != 0 {
		t.Fatalf("first sample presentation=%v want 10s (no restart at 0)", pres)
	}

	// The same absolute instant converted back through p1 yields the PTO,
	// proving the audio track continues on one clock rather than restarting.
	_, _, media, err := m.PresentationToMedia(sec(10), "audio", "main", "en")
	if err != nil {
		t.Fatal(err)
	}
	if media.Cmp(first) != 0 {
		t.Fatalf("boundary media=%v want %v", media, first)
	}
}

func TestMappingRejectsGapAndOverflow(t *testing.T) {
	in := []InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(2)},
		{ID: "b", Order: 1, Start: sec(5), Duration: sec(2),
			Sets: []AdaptationSet{{ContentType: "audio", Timescale: 48000, PTO: NewRat(0, 48000), Fingerprint: "x"}}},
	}
	tl, _ := Normalize(in, Config{TimelineTimescale: 90000})
	m := NewMapping(tl)

	if _, _, _, err := m.PresentationToMedia(sec(3), "audio", "", ""); err == nil {
		t.Fatal("expected error mapping a gap instant")
	}
	if _, err := m.PeriodToPresentation(1, sec(99)); err == nil {
		t.Fatal("expected out-of-range error beyond period duration")
	}
}

func TestAdaptationSetSelectionDeterministic(t *testing.T) {
	p := Period{
		UID: 0, Start: sec(0), Duration: sec(1),
		Sets: []AdaptationSet{
			{ContentType: "audio", Lang: "fr", Timescale: 48000, PTO: NewRat(0, 48000), Fingerprint: "fr"},
			{ContentType: "audio", Role: "main", Lang: "en", Timescale: 48000, PTO: NewRat(0, 48000), Fingerprint: "en"},
		},
	}
	got, err := p.findSet("audio", "main", "en")
	if err != nil {
		t.Fatal(err)
	}
	if got.Fingerprint != "en" {
		t.Fatalf("selected %q want en", got.Fingerprint)
	}
}
