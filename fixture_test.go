package dvdifo_test

import (
	"bytes"
	"os"
	"testing"

	"dvdifo"
	"dvdifo/internal/testfixture"
)

const fixtureJSON = "testdata/angle.json"

func loadFixture(t *testing.T) *dvdifo.IFO {
	t.Helper()
	spec, err := testfixture.Load(fixtureJSON)
	if err != nil {
		t.Fatal(err)
	}
	data, err := testfixture.Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	ifo, err := dvdifo.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return ifo
}

func TestResolveChapterSelectsAngleCell(t *testing.T) {
	ifo := loadFixture(t)

	angle1, err := ifo.ResolveChapter(1, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if angle1.Cell != 2 || angle1.VOB.FirstSector != 300 {
		t.Fatalf("angle 1 got cell %d sector %d", angle1.Cell, angle1.VOB.FirstSector)
	}
	if angle1.AngleCount != 2 {
		t.Fatalf("angle count = %d, want 2", angle1.AngleCount)
	}

	angle2, err := ifo.ResolveChapter(1, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if angle2.Cell != 3 || angle2.VOB.FirstSector != 500 {
		t.Fatalf("angle 2 got cell %d sector %d", angle2.Cell, angle2.VOB.FirstSector)
	}
	if angle2.StartTime != angle1.StartTime {
		t.Fatalf("angle changed chapter time: %s vs %s", angle1.StartTime, angle2.StartTime)
	}
}

func TestChapterTimeIsNotVOBOffset(t *testing.T) {
	ifo := loadFixture(t)
	if got := ifo.PGCs[0].Duration.Seconds(); got != 45 {
		t.Fatalf("PGC duration = %gs, want 45s", got)
	}
	target, err := ifo.ResolveChapter(1, 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if target.StartTime.Seconds() != 30 {
		t.Fatalf("chapter time = %s, want 00:00:30.000", target.StartTime)
	}
	if target.VOB.FirstSector != 700 {
		t.Fatalf("VOB first sector = %d, want 700", target.VOB.FirstSector)
	}
	if target.VOB.VOBID != 1 || target.VOB.CellID != 4 {
		t.Fatalf("VOB address = %+v", target.VOB)
	}
}

func TestChaptersUsesCanonicalAngleTimeline(t *testing.T) {
	ifo := loadFixture(t)
	chapters, err := ifo.Chapters(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 {
		t.Fatalf("got %d chapters, want 3", len(chapters))
	}
	want := []dvdifo.Duration{0, 900000, 2700000}
	for i, target := range chapters {
		if target.StartTime != want[i] {
			t.Errorf("chapter %d time = %d ticks, want %d", i+1, target.StartTime, want[i])
		}
	}
}

func TestRejectsUnknownAngle(t *testing.T) {
	ifo := loadFixture(t)
	if _, err := ifo.ResolveChapter(1, 2, 3); err == nil {
		t.Fatal("angle 3 unexpectedly resolved")
	}
}

func TestAngleDoesNotOffsetNonAngleChapter(t *testing.T) {
	ifo := loadFixture(t)
	before, err := ifo.ResolveChapter(1, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	after, err := ifo.ResolveChapter(1, 3, 2)
	if err != nil {
		t.Fatal(err)
	}
	if before.Cell != 1 || before.VOB.FirstSector != 100 {
		t.Fatalf("chapter before angle block = %+v", before)
	}
	if after.Cell != 4 || after.VOB.FirstSector != 700 {
		t.Fatalf("chapter after angle block = %+v", after)
	}
}

func TestSampleIFOFileMatchesStructuredFixture(t *testing.T) {
	want := loadFixture(t)
	got, err := dvdifo.Open("testdata/angle.ifo")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Titles) != len(want.Titles) || len(got.PGCs) != len(want.PGCs) {
		t.Fatalf("sample table counts differ: %#v", got)
	}
	gotTarget, err := got.ResolveChapter(1, 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	wantTarget, err := want.ResolveChapter(1, 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if gotTarget != wantTarget {
		t.Fatalf("sample target %+v, want %+v", gotTarget, wantTarget)
	}
}

func TestFixtureBinaryIsReproducible(t *testing.T) {
	spec, err := testfixture.Load(fixtureJSON)
	if err != nil {
		t.Fatal(err)
	}
	want, err := testfixture.Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("testdata/angle.ifo")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("testdata/angle.ifo is stale; run go generate ./...")
	}
}
