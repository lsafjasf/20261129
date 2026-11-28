package menu

import (
	"strings"
	"testing"

	"bdstn/internal/m2ts"
	"bdstn/internal/mpls"
)

func stream(kind mpls.StreamKind, idx int, pid uint16, lang string) mpls.Stream {
	return mpls.Stream{
		Kind:    kind,
		Index:   idx,
		Entry:   mpls.StreamEntry{StreamType: 0x01, PID: pid},
		Attrs:   mpls.StreamAttributes{Language: lang},
		Default: idx == 0,
	}
}

func playlist(streams ...mpls.Stream) *mpls.Playlist {
	return &mpls.Playlist{PlayItems: []mpls.PlayItem{{
		ClipFile: "00001",
		STN:      mpls.STNTable{Streams: streams},
	}}}
}

func pmtWith(rows ...m2ts.ProgramStream) *m2ts.ProgramMap {
	return &m2ts.ProgramMap{Streams: rows}
}

func resolver(pm *m2ts.ProgramMap, err error) func(string) (*m2ts.ProgramMap, error) {
	return func(string) (*m2ts.ProgramMap, error) { return pm, err }
}

func build(t *testing.T, pl *mpls.Playlist, pm *m2ts.ProgramMap) *Mapping {
	t.Helper()
	ms, err := Build(pl, resolver(pm, nil))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(ms) != 1 {
		t.Fatalf("mappings = %d", len(ms))
	}
	return ms[0]
}

func TestMappingOK(t *testing.T) {
	pl := playlist(
		stream(mpls.KindAudio, 0, 0x1100, "eng"),
		stream(mpls.KindAudio, 1, 0x1101, "jpn"),
		stream(mpls.KindSubtitle, 0, 0x1200, "eng"),
	)
	pm := pmtWith(
		m2ts.ProgramStream{PID: 0x1100, Language: "eng"},
		m2ts.ProgramStream{PID: 0x1101, Language: "jpn"},
		m2ts.ProgramStream{PID: 0x1200, Language: "eng"},
	)
	m := build(t, pl, pm)
	if !m.Submittable() {
		t.Fatalf("should be submittable, issues: %+v", m.Issues)
	}
	if len(m.Options) != 3 {
		t.Fatalf("options = %d", len(m.Options))
	}
	def := m.Options[0]
	if !def.Default || def.PID != 0x1100 || def.Language != "eng" {
		t.Errorf("default option = %+v", def)
	}
}

func TestDuplicateLanguageBlocks(t *testing.T) {
	pl := playlist(
		stream(mpls.KindSubtitle, 0, 0x1200, "eng"),
		stream(mpls.KindSubtitle, 1, 0x1201, "eng"),
	)
	pm := pmtWith(
		m2ts.ProgramStream{PID: 0x1200, Language: "eng"},
		m2ts.ProgramStream{PID: 0x1201, Language: "eng"},
	)
	m := build(t, pl, pm)
	if m.Submittable() {
		t.Fatal("duplicate language must block submission")
	}
	if !strings.Contains(m.Issues[0].Message, "duplicate subtitle language") {
		t.Errorf("issue = %q", m.Issues[0].Message)
	}
}

func TestMissingPIDBlocks(t *testing.T) {
	pl := playlist(stream(mpls.KindAudio, 0, 0x1100, "eng"))
	pm := pmtWith(m2ts.ProgramStream{PID: 0x1101, Language: "eng"})
	m := build(t, pl, pm)
	if m.Submittable() {
		t.Fatal("missing PID must block submission")
	}
	if !strings.Contains(m.Issues[0].Message, "missing from M2TS program map") {
		t.Errorf("issue = %q", m.Issues[0].Message)
	}
}

func TestLanguageMismatchBlocks(t *testing.T) {
	pl := playlist(stream(mpls.KindAudio, 0, 0x1100, "eng"))
	pm := pmtWith(m2ts.ProgramStream{PID: 0x1100, Language: "fre"})
	m := build(t, pl, pm)
	if m.Submittable() {
		t.Fatal("STN/PMT language mismatch must block submission")
	}
	if !strings.Contains(m.Issues[0].Message, "language mismatch") {
		t.Errorf("issue = %q", m.Issues[0].Message)
	}
}

func TestMissingLanguageWarnsOnly(t *testing.T) {
	pl := playlist(stream(mpls.KindAudio, 0, 0x1100, ""))
	pm := pmtWith(m2ts.ProgramStream{PID: 0x1100})
	m := build(t, pl, pm)
	if !m.Submittable() {
		t.Fatal("missing language should warn, not block")
	}
	if len(m.Issues) != 1 || m.Issues[0].Severity != Warning {
		t.Errorf("issues = %+v", m.Issues)
	}
}

func TestPMTLoadFailureBlocks(t *testing.T) {
	pl := playlist(stream(mpls.KindAudio, 0, 0x1100, "eng"))
	ms, err := Build(pl, resolver(nil, errFake))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if ms[0].Submittable() {
		t.Fatal("unreadable clip must block submission")
	}
}

type fakeErr struct{}

func (fakeErr) Error() string { return "fake" }

var errFake = fakeErr{}
