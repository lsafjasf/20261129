package bd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectFindsSegmentOutliersAndBadChapters(t *testing.T) {
	root := writeDisc(t,
		[]piSpec{{clip: "00001", stc: 0, in: 0, out: 1_000_000, conn: 1, video: 1, audio: 2}},
		[]markSpec{
			{typ: 1, ref: 0, time: 0},
			{typ: 1, ref: 0, time: 1_000_000},
		},
		[]Segment{{ATCIndex: 0, STCID: 0, SPNStart: 0, PresentationStart: 45000, PresentationEnd: 900000}},
	)

	report, err := InspectPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Playlists) != 1 || len(report.Playlists[0].PlayItems) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	item := report.Playlists[0].PlayItems[0]
	if item.Playable {
		t.Fatal("PlayItem should be unplayable")
	}
	if !hasCode(report.Findings, "PI_IN_BEFORE_SEGMENT") ||
		!hasCode(report.Findings, "PI_OUT_AFTER_SEGMENT") ||
		!hasCode(report.Findings, "MARK_OUTSIDE_SEGMENT") {
		t.Fatalf("missing expected findings: %+v", report.Findings)
	}
	for _, chapter := range report.Playlists[0].Chapters {
		if chapter.Status != "invalid" {
			t.Fatalf("chapter should be invalid: %+v", chapter)
		}
	}
	if report.Summary.Errors != 4 {
		t.Fatalf("errors = %d, findings: %+v", report.Summary.Errors, report.Findings)
	}
}

func TestInspectChapterTimelineAcrossPlayItems(t *testing.T) {
	const seconds = uint32(TicksPerSecond)
	root := writeDisc(t,
		[]piSpec{
			{clip: "00001", stc: 0, in: 0, out: 60 * seconds, conn: 1, video: 1, audio: 2},
			{clip: "00001", stc: 0, in: 10 * seconds, out: 70 * seconds, conn: 1, video: 1, audio: 2},
		},
		[]markSpec{
			{typ: 1, ref: 0, time: 0},
			{typ: 1, ref: 1, time: 10 * seconds},
			{typ: 1, ref: 1, time: 30 * seconds},
		},
		[]Segment{{ATCIndex: 0, STCID: 0, SPNStart: 0, PresentationStart: 0, PresentationEnd: 200 * seconds}},
	)

	report, err := InspectPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.Errors != 0 {
		t.Fatalf("unexpected findings: %+v", report.Findings)
	}
	chapters := report.Playlists[0].Chapters
	if len(chapters) != 3 {
		t.Fatalf("chapters = %d", len(chapters))
	}
	if chapters[1].Timeline != 60*TicksPerSecond ||
		chapters[2].Timeline != 80*TicksPerSecond {
		t.Fatalf("unexpected timeline: %+v", chapters)
	}
	if chapters[1].PlayItemRef != 1 || chapters[1].Status != "ok" {
		t.Fatalf("unexpected second chapter: %+v", chapters[1])
	}
}

func TestInspectReportsMissingClipInfo(t *testing.T) {
	dir := t.TempDir()
	playlistDir := filepath.Join(dir, "BDMV", "PLAYLIST")
	if err := os.MkdirAll(playlistDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := buildMPLS(
		[]piSpec{{clip: "12345", stc: 0, in: 0, out: 45000, video: 1}},
		nil,
	)
	path := filepath.Join(playlistDir, "00001.mpls")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := InspectPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(report.Findings, "PI_CLIPINFO_MISSING") {
		t.Fatalf("missing clip finding: %+v", report.Findings)
	}
}

func TestInspectRejectsMarkBeforeInTimeAndMissingPlayItem(t *testing.T) {
	const seconds = uint32(TicksPerSecond)
	root := writeDisc(t,
		[]piSpec{{clip: "00001", stc: 0, in: 10 * seconds, out: 20 * seconds, video: 1}},
		[]markSpec{
			{typ: 1, ref: 0, time: 0},
			{typ: 1, ref: 9, time: 15 * seconds},
		},
		[]Segment{{ATCIndex: 0, STCID: 0, SPNStart: 0, PresentationStart: 0, PresentationEnd: 30 * seconds}},
	)

	report, err := InspectPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(report.Findings, "MARK_BEFORE_PLAYITEM") ||
		!hasCode(report.Findings, "MARK_PLAYITEM_NOT_FOUND") {
		t.Fatalf("unexpected findings: %+v", report.Findings)
	}
	for _, chapter := range report.Playlists[0].Chapters {
		if chapter.Status != "invalid" {
			t.Fatalf("chapter should be invalid: %+v", chapter)
		}
	}
}

func writeDisc(t *testing.T, items []piSpec, marks []markSpec, segments []Segment) string {
	t.Helper()
	dir := t.TempDir()
	playlistDir := filepath.Join(dir, "BDMV", "PLAYLIST")
	clipDir := filepath.Join(dir, "BDMV", "CLIPINF")
	if err := os.MkdirAll(playlistDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(clipDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(playlistDir, "00001.mpls"), buildMPLS(items, marks), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clipDir, "00001.clpi"), buildCLPI(segments), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func hasCode(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}
