package dash

import (
	"errors"
	"testing"
)

func sec(v int64) Rat { return NewRat(v, 1) }

func audioSet(pto int64, fp string) AdaptationSet {
	return AdaptationSet{
		ContentType: "audio",
		Role:        "main",
		Lang:        "en",
		Timescale:   48000,
		PTO:         NewRat(pto, 48000),
		Fingerprint: fp,
	}
}

func TestInferDurationsFromSuccessor(t *testing.T) {
	in := []InputPeriod{
		{ID: "p0", Order: 0, Start: sec(0)},
		{ID: "p1", Order: 1, Start: sec(5), Duration: sec(5)},
	}
	tl, err := Normalize(in, Config{TimelineTimescale: 90000})
	if err != nil {
		t.Fatal(err)
	}
	if tl.Periods[0].Duration.Cmp(sec(5)) != 0 {
		t.Fatalf("inferred duration = %v want 5s", tl.Periods[0].Duration)
	}
}

func TestOverlapPreferNewerTruncatesEarlier(t *testing.T) {
	in := []InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10), Sets: []AdaptationSet{audioSet(0, "f")}},
		{ID: "b", Order: 1, Start: sec(8), Duration: sec(4), Sets: []AdaptationSet{audioSet(0, "g")}},
	}
	tl, err := Normalize(in, Config{Overlap: OverlapPreferNewer, TimelineTimescale: 90000})
	if err != nil {
		t.Fatal(err)
	}
	if tl.Periods[0].Duration.Cmp(sec(8)) != 0 {
		t.Fatalf("earlier period not truncated: duration=%v", tl.Periods[0].Duration)
	}
	if tl.Periods[0].Kind != PeriodEarlyTerminated {
		t.Fatalf("kind=%v want EarlyTerminated", tl.Periods[0].Kind)
	}
	if tl.Periods[0].Trimmed.Cmp(sec(2)) != 0 {
		t.Fatalf("trimmed=%v want 2s", tl.Periods[0].Trimmed)
	}
	if tl.Periods[1].Start.Cmp(sec(8)) != 0 || tl.Periods[1].Duration.Cmp(sec(4)) != 0 {
		t.Fatalf("newer period must stay intact: %+v", tl.Periods[1])
	}
}

func TestOverlapPreferOlderShiftsLater(t *testing.T) {
	in := []InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(10)},
		{ID: "b", Order: 1, Start: sec(8), Duration: sec(4)},
	}
	tl, err := Normalize(in, Config{Overlap: OverlapPreferOlder, TimelineTimescale: 90000})
	if err != nil {
		t.Fatal(err)
	}
	if tl.Periods[0].Duration.Cmp(sec(10)) != 0 {
		t.Fatalf("older period must keep duration: %v", tl.Periods[0].Duration)
	}
	if tl.Periods[1].Start.Cmp(sec(10)) != 0 {
		t.Fatalf("later period start=%v want 10s", tl.Periods[1].Start)
	}
	if tl.Periods[1].Duration.Cmp(sec(2)) != 0 {
		t.Fatalf("later duration=%v want 2s", tl.Periods[1].Duration)
	}
}

func TestContainedPeriodMarkedNotPlayable(t *testing.T) {
	in := []InputPeriod{
		{ID: "outer", Order: 0, Start: sec(0), Duration: sec(10)},
		{ID: "inner", Order: 1, Start: sec(3), Duration: sec(2)},
	}
	tl, _ := Normalize(in, Config{Overlap: OverlapPreferNewer, TimelineTimescale: 90000})
	if tl.Periods[1].Kind != PeriodContained {
		t.Fatalf("inner kind=%v want Contained", tl.Periods[1].Kind)
	}
	if tl.AtTime(sec(4)) == nil || tl.AtTime(sec(4)).ManifestID != "outer" {
		t.Fatal("contained period must not own presentation time")
	}
}

func TestGapDetected(t *testing.T) {
	in := []InputPeriod{
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(4)},
		{ID: "b", Order: 1, Start: sec(6), Duration: sec(4)},
	}
	tl, _ := Normalize(in, Config{TimelineTimescale: 90000})
	if len(tl.Gaps) != 1 {
		t.Fatalf("gaps=%v want one", tl.Gaps)
	}
	g := tl.Gaps[0]
	if g.From.Cmp(sec(4)) != 0 || g.To.Cmp(sec(6)) != 0 {
		t.Fatalf("gap bounds wrong: %+v", g)
	}
	if tl.AtTime(sec(5)) != nil {
		t.Fatal("gap time must resolve to no period")
	}
}

func TestDuplicateIDsReportedButTimelineBuilt(t *testing.T) {
	in := []InputPeriod{
		{ID: "same", Order: 0, Start: sec(0), Duration: sec(2)},
		{ID: "same", Order: 1, Start: sec(2), Duration: sec(2)},
	}
	tl, err := Normalize(in, Config{TimelineTimescale: 90000})
	var dup *DuplicateIDError
	if !errors.As(err, &dup) {
		t.Fatalf("expected DuplicateIDError, got %v", err)
	}
	if dup.Count != 2 {
		t.Fatalf("count=%d want 2", dup.Count)
	}
	if tl.Periods[0].UID == tl.Periods[1].UID {
		t.Fatal("duplicate manifest ids must still yield distinct UIDs")
	}
}

func TestDeterministicOrderingOnTie(t *testing.T) {
	in := []InputPeriod{
		{ID: "z", Order: 2, Start: sec(0), Duration: sec(1)},
		{ID: "a", Order: 0, Start: sec(0), Duration: sec(1)},
	}
	tl, _ := Normalize(in, Config{TimelineTimescale: 90000})
	if tl.Periods[0].ManifestID != "a" {
		t.Fatalf("tie break failed, first=%s", tl.Periods[0].ManifestID)
	}
}
