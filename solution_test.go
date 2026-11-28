package bdav

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const fixturePID = 0x1011

func scanFixture(t *testing.T, entries []epFixtureEntry, aus map[uint32]PTS90, packets int) (*CLPI, *ClipIndex) {
	t.Helper()
	clpi, err := ParseCLPI(makeCLPI(t, fixturePID, entries, uint32(packets), true))
	if err != nil {
		t.Fatalf("ParseCLPI: %v", err)
	}
	clip, err := ScanClip(bytes.NewReader(makeM2TS(packets, fixturePID, aus)), ScanOptions{})
	if err != nil {
		t.Fatalf("ScanClip: %v", err)
	}
	return clpi, clip
}

func TestVerifyValidEPMap(t *testing.T) {
	clpi, clip := scanFixture(t, fixtureEntries(),
		map[uint32]PTS90{10: 92160, 20: 184320}, 30)
	if got := len(clpi.EPStreams); got != 1 {
		t.Fatalf("EP streams = %d, want 1", got)
	}
	if got := clpi.EPStreams[0].Entries[1].PTS; got != 92160 {
		t.Fatalf("decoded EP PTS = %s, want %s", got, MediaTime(92160))
	}
	report := Verify(clpi, clip, DefaultVerifyOptions())
	if !report.Valid || report.ErrorCount != 0 {
		t.Fatalf("valid fixture rejected: %+v", report.Issues)
	}
	if report.Streams[0].ValidEntries != 2 {
		t.Fatalf("valid entries = %d, want 2", report.Streams[0].ValidEntries)
	}
}

func TestVerifyDetectsSPNAndTimestampMismatch(t *testing.T) {
	t.Run("SPN", func(t *testing.T) {
		entries := fixtureEntries()
		entries[1].spn = 21
		clpi, clip := scanFixture(t, entries,
			map[uint32]PTS90{10: 92160, 20: 184320}, 30)
		report := Verify(clpi, clip, DefaultVerifyOptions())
		if report.Valid || !hasIssue(report.Issues, "ep_spn_not_access_unit") {
			t.Fatalf("offset error not reported: %+v", report.Issues)
		}
	})
	t.Run("timestamp", func(t *testing.T) {
		entries := fixtureEntries()
		entries[1].pts = 92416
		clpi, clip := scanFixture(t, entries,
			map[uint32]PTS90{10: 92160, 20: 184320}, 30)
		report := Verify(clpi, clip, DefaultVerifyOptions())
		if report.Valid || !hasIssue(report.Issues, "ep_timestamp_mismatch") {
			t.Fatalf("timestamp error not reported: %+v", report.Issues)
		}
	})
}

func TestResolveChapterWithValidIndex(t *testing.T) {
	clpi, clip := scanFixture(t, fixtureEntries(),
		map[uint32]PTS90{10: 92160, 20: 184320}, 30)
	marks := []ClipMark{{Type: 1, Time: 69120}}
	report, err := ResolveChapters(clpi, clip, marks, ChapterOptions{})
	if err != nil {
		t.Fatalf("ResolveChapters: %v", err)
	}
	if len(report.Mappings) != 1 {
		t.Fatalf("mappings = %d", len(report.Mappings))
	}
	m := report.Mappings[0]
	if m.SPN != 10 || m.PacketOffset != 10*SourcePacketSize || m.MediaTime != 46080 {
		t.Fatalf("unexpected mapping: %+v", m)
	}
	if m.Corrected || !report.Valid {
		t.Fatalf("valid mapping marked invalid: %+v", report)
	}
}

func TestResolveChapterCorrectsBadEPIndex(t *testing.T) {
	entries := fixtureEntries()
	entries[0].spn = 11
	clpi, clip := scanFixture(t, entries,
		map[uint32]PTS90{10: 92160, 20: 184320}, 30)
	report, err := ResolveChapters(clpi, clip, []ClipMark{{Type: 1, Time: 46080}}, ChapterOptions{})
	if err != nil {
		t.Fatalf("ResolveChapters: %v", err)
	}
	m := report.Mappings[0]
	if !m.Corrected || m.SPN != 10 || m.MediaTime != 46080 {
		t.Fatalf("mapping not corrected to actual AU: %+v", m)
	}
	if !hasIssue(report.Issues, "chapter_index_corrected") {
		t.Fatalf("correction issue missing: %+v", report.Issues)
	}
}

func TestMissingIndexNeverFallsBackToStart(t *testing.T) {
	clpi, err := ParseCLPI(makeCLPI(t, fixturePID, fixtureEntries(), 30, false))
	if err != nil {
		t.Fatalf("ParseCLPI: %v", err)
	}
	clip, err := ScanClip(bytes.NewReader(makeM2TS(30, fixturePID,
		map[uint32]PTS90{0: 0, 10: 92160})), ScanOptions{})
	if err != nil {
		t.Fatalf("ScanClip: %v", err)
	}
	report, err := ResolveChapters(clpi, clip, []ClipMark{{Type: 1, Time: 0}}, ChapterOptions{})
	if !errors.Is(err, ErrEPMapMissing) {
		t.Fatalf("error = %v, want ErrEPMapMissing", err)
	}
	if report == nil || len(report.Mappings) != 0 || report.Valid {
		t.Fatalf("unexpected missing-index report: %+v", report)
	}
}

func TestBeforeFirstIndexedPointIsRejected(t *testing.T) {
	clpi, clip := scanFixture(t, fixtureEntries(),
		map[uint32]PTS90{10: 92160, 20: 184320}, 30)
	report, err := ResolveChapters(clpi, clip, []ClipMark{{Type: 1, Time: 0}}, ChapterOptions{})
	if !errors.Is(err, ErrChapterNotIndexed) {
		t.Fatalf("error = %v, want ErrChapterNotIndexed; report=%+v entries=%+v", err, report, clpi.EPStreams[0].Entries)
	}
	if len(report.Mappings) != 0 || report.Valid {
		t.Fatalf("out-of-range chapter should not produce a fallback: %+v", report.Mappings)
	}
	for _, issue := range report.Issues {
		if issue.Code == "chapter_not_indexed" {
			return
		}
	}
	t.Fatalf("chapter_not_indexed issue missing: %+v", report.Issues)
}

func TestParseMPLSAndPlaylistChapters(t *testing.T) {
	mark := ClipMark{Type: 1, PlayItemRef: 0, Time: 46080}
	data := makeMPLS(playlistFixture{clipID: "00001", in: 0, out: 92160, marks: []ClipMark{mark}})
	pl, err := ParseMPLS(data)
	if err != nil {
		t.Fatalf("ParseMPLS: %v", err)
	}
	if len(pl.PlayItems) != 1 || pl.PlayItems[0].ClipID != "00001" {
		t.Fatalf("playitem parse failed: %+v", pl.PlayItems)
	}
	chapters := pl.Chapters()
	if len(chapters) != 1 || chapters[0].Time != 46080 {
		t.Fatalf("chapter parse failed: %+v", chapters)
	}
}

func TestCLIReportsChapterMapping(t *testing.T) {
	if testing.Short() {
		t.Skip("CLI integration test")
	}
	dir := t.TempDir()
	mustWrite := func(name string, data []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	clpiPath := mustWrite("00001.clpi", makeCLPI(t, fixturePID, fixtureEntries(), 30, true))
	clipPath := mustWrite("00001.m2ts", makeM2TS(30, fixturePID,
		map[uint32]PTS90{10: 92160, 20: 184320}))
	plPath := mustWrite("00000.mpls", makeMPLS(playlistFixture{
		clipID: "00001", in: 0, out: 92160,
		marks: []ClipMark{{Type: 1, Time: 46080}},
	}))
	cmd := exec.Command("go", "run", "./cmd/bdavchapter", "-json",
		"-clpi", clpiPath, "-clip", clipPath, "-playlist", plPath)
	cmd.Dir = "."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("CLI failed: %v", err)
	}
	var report struct {
		Valid     bool `json:"valid"`
		EPStreams []struct {
			PID     uint16 `json:"pid"`
			Entries []struct {
				SPN uint32 `json:"spn"`
			} `json:"entries"`
		} `json:"epStreams"`
		Chapters struct {
			Mappings []struct {
				SPN       uint32 `json:"spn"`
				MediaTime int64  `json:"mediaTime"`
			} `json:"mappings"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("decode CLI JSON: %v\n%s", err, out)
	}
	if !report.Valid || len(report.EPStreams) != 1 || len(report.Chapters.Mappings) != 1 {
		t.Fatalf("unexpected CLI report: %+v", report)
	}
	if got := report.Chapters.Mappings[0]; got.SPN != 10 || got.MediaTime != 46080 {
		t.Fatalf("unexpected CLI mapping: %+v", got)
	}
}

func TestCLIMissingIndexExitsWithoutStartFallback(t *testing.T) {
	if testing.Short() {
		t.Skip("CLI integration test")
	}
	dir := t.TempDir()
	clpiPath := filepath.Join(dir, "00001.clpi")
	clipPath := filepath.Join(dir, "00001.m2ts")
	if err := os.WriteFile(clpiPath, makeCLPI(t, fixturePID, fixtureEntries(), 30, false), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clipPath, makeM2TS(30, fixturePID,
		map[uint32]PTS90{0: 0, 10: 92160}), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "run", "./cmd/bdavchapter",
		"-clpi", clpiPath, "-clip", clipPath, "-chapter-time", "0")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("exit error = %v, output:\n%s", err, out)
	}
	text := string(out)
	if !bytes.Contains(out, []byte("chapter_ep_map_missing")) {
		t.Fatalf("missing-index issue not reported:\n%s", text)
	}
	if bytes.Contains(out, []byte("chapter index=")) {
		t.Fatalf("missing index produced a fallback mapping:\n%s", text)
	}
}

func hasIssue(issues []Issue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}
