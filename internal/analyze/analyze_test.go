package analyze

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"bluraybranch/internal/model"
)

func loadManifest(t *testing.T, name string) model.Manifest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	var m model.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return m
}

func analyze(t *testing.T, m model.Manifest) []Finding {
	t.Helper()
	a, err := New(m)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a.Analyze()
}

func kinds(fs []Finding) map[string]int {
	out := make(map[string]int)
	for _, f := range fs {
		out[f.Kind]++
	}
	return out
}

func errorsOnly(fs []Finding) []Finding {
	var out []Finding
	for _, f := range fs {
		if f.Severity == SeverityError {
			out = append(out, f)
		}
	}
	return out
}

func TestCleanManifestHasNoErrorsOrWarnings(t *testing.T) {
	fs := analyze(t, loadManifest(t, "clean_manifest.json"))
	for _, f := range fs {
		if f.Severity != SeverityInfo {
			t.Fatalf("unexpected %s finding %q: %s", f.Severity, f.Kind, f.Message)
		}
	}
	if got := kinds(fs)["shared_segment"]; got != 2 {
		t.Fatalf("expected 2 shared_segment infos, got %d", got)
	}
}

func TestDemoManifestFindsDuplicationAndTruncation(t *testing.T) {
	fs := analyze(t, loadManifest(t, "demo_manifest.json"))
	got := kinds(fs)
	want := []string{
		"frame_boundary_mismatch",
		"preroll_overlap_duplication",
		"subframe_entry",
	}
	for _, k := range want {
		if got[k] == 0 {
			t.Errorf("expected at least one %q finding, got %v", k, got)
		}
	}
	for _, f := range fs {
		if f.Kind == "preroll_overlap_duplication" && f.Duration90k <= 0 {
			t.Errorf("duplication finding must carry positive duration: %+v", f)
		}
		if f.Kind == "frame_boundary_mismatch" && f.Duration90k != 198720 {
			t.Errorf("frame mismatch duration = %d, want 198720 (69 AC3 frames)", f.Duration90k)
		}
	}
	if len(errorsOnly(fs)) == 0 {
		t.Fatal("expected error-severity findings")
	}
}

func TestTimelineGapAndOverlap(t *testing.T) {
	fs := analyze(t, loadManifest(t, "timeline_manifest.json"))
	got := kinds(fs)
	if got["timeline_gap_truncation"] != 1 {
		t.Errorf("expected 1 timeline gap, got %v", got)
	}
	if got["timeline_overlap_duplication"] != 1 {
		t.Errorf("expected 1 timeline overlap, got %v", got)
	}
	for _, f := range fs {
		switch f.Kind {
		case "timeline_gap_truncation":
			if f.Duration90k != 200000 {
				t.Errorf("gap duration = %d, want 200000", f.Duration90k)
			}
		case "timeline_overlap_duplication":
			if f.Duration90k != 200000 {
				t.Errorf("overlap duration = %d, want 200000", f.Duration90k)
			}
		}
	}
}
