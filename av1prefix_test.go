package av1prefix

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestFixedBitstreamDependencyTable(t *testing.T) {
	_, data := loadFixedFixture(t)
	report := Analyze(data)

	if report.FirstBreak != nil {
		t.Fatalf("clean fixture has a break: %+v", report.FirstBreak)
	}
	if len(report.Frames) != 3 || len(report.Tiles) != 6 {
		t.Fatalf("got frames=%d tiles=%d, want 3 and 6", len(report.Frames), len(report.Tiles))
	}
	if !report.Frames[0].Complete || !report.Frames[0].KeyFrame {
		t.Fatalf("frame-0 should be a complete key frame: %+v", report.Frames[0])
	}
	if report.Frames[0].TileCols != 2 || report.Frames[0].TileRows != 1 {
		t.Fatalf("unexpected frame-0 tile layout: %+v", report.Frames[0])
	}

	frameOBU := report.OBUs[2]
	if frameOBU.Type != OBUFrame || frameOBU.FrameID != "frame-0" || len(frameOBU.TileIDs) != 2 {
		t.Fatalf("frame OBU is not linked to frame/tiles: %+v", frameOBU)
	}
	if !containsString(report.Frames[0].DependsOn, "obu-1") {
		t.Fatalf("frame-0 does not depend on sequence header: %+v", report.Frames[0].DependsOn)
	}
}

func TestOBUsSpanningNetworkSlices(t *testing.T) {
	_, data := loadFixedFixture(t)
	cuts := []int{1, 5, 19, 63, 257, 701, 1200, 1232, 1604, 1900}
	var slices []NetworkSlice
	start := 0
	for i, end := range append(cuts, len(data)) {
		slices = append(slices, NetworkSlice{ID: fmt.Sprintf("cut-%d", i), Data: data[start:end]})
		start = end
	}
	report := AnalyzeSlices(slices)
	if report.FirstBreak != nil {
		t.Fatalf("spanning slices produced a false break: %+v", report.FirstBreak)
	}
	if len(report.Frames) != 3 || len(report.Tiles) != 6 {
		t.Fatalf("got frames=%d tiles=%d, want 3 and 6", len(report.Frames), len(report.Tiles))
	}
	for _, frame := range report.Frames {
		if !frame.Complete {
			t.Fatalf("frame incomplete after arbitrary slicing: %+v", frame)
		}
	}
}

func TestEarliestBreakAndPlayablePrefix(t *testing.T) {
	fixture, _ := loadFixedFixture(t)
	slices := damagedSlices(fixture)
	report := AnalyzeSlices(slices)

	if report.FirstBreak == nil {
		t.Fatal("expected a frame-breaking boundary")
	}
	if report.FirstBreak.BoundaryIndex != 8 || report.FirstBreak.FrameID != "frame-1" {
		t.Fatalf("unexpected first break: %+v", report.FirstBreak)
	}
	if len(report.SliceIDs) != 9 || report.SliceIDs[8] != "s8" {
		t.Fatalf("slice provenance missing: %+v", report.SliceIDs)
	}
	if !strings.Contains(report.FirstBreak.Reason, "missing") {
		t.Fatalf("unexpected break reason: %s", report.FirstBreak.Reason)
	}
	if len(report.Frames) != 2 || !report.Frames[0].Complete || report.Frames[1].Complete {
		t.Fatalf("unexpected frame completeness: %+v", report.Frames)
	}

	metadataIssue := findIssue(report, IssueTruncatedMetadata)
	if metadataIssue == nil || metadataIssue.Severity != SeverityWarning || metadataIssue.BoundaryIndex != 5 {
		t.Fatalf("truncated metadata was not classified correctly: %+v", metadataIssue)
	}
	duplicateIssue := findIssue(report, IssueDuplicateTileGroup)
	if duplicateIssue == nil || duplicateIssue.Severity != SeverityInfo {
		t.Fatalf("duplicate tile group was not classified correctly: %+v", duplicateIssue)
	}
	if !report.OBUs[5].Duplicate || !report.OBUs[6].Dropped {
		t.Fatalf("duplicate/metadata OBU flags missing: %+v %+v", report.OBUs[5], report.OBUs[6])
	}
	if !dependsOnAll(report.OBUs[3].DependsOn, "obu-1", "obu-2") {
		t.Fatalf("tile group dependencies are incomplete: %+v", report.OBUs[3].DependsOn)
	}

	prefix, err := RebuildPlayablePrefix(slices)
	if err != nil {
		t.Fatal(err)
	}
	want := joinBytes(slices[0].Data, slices[1].Data, slices[2].Data, slices[3].Data)
	if !bytes.Equal(prefix.Data, want) {
		t.Fatalf("prefix mismatch: got %d bytes want %d", len(prefix.Data), len(want))
	}
	if prefix.FrameCount != 1 || prefix.LastFrameID != "frame-0" {
		t.Fatalf("unexpected prefix summary: %+v", prefix)
	}

	clean := Analyze(prefix.Data)
	if clean.FirstBreak != nil || len(clean.Frames) != 1 || !clean.Frames[0].Complete {
		t.Fatalf("rebuilt prefix is not clean: break=%+v frames=%+v", clean.FirstBreak, clean.Frames)
	}
	if findIssue(clean, IssueDuplicateTileGroup) != nil || findIssue(clean, IssueTruncatedMetadata) != nil {
		t.Fatalf("rebuilt prefix retained dropped OBUs")
	}
}

func TestTruncatedMetadataDoesNotBreakFollowingFrame(t *testing.T) {
	fixture, _ := loadFixedFixture(t)
	slices := metadataOnlySlices(fixture)
	report := AnalyzeSlices(slices)

	if report.FirstBreak != nil {
		t.Fatalf("metadata truncation incorrectly broke a frame: %+v", report.FirstBreak)
	}
	if len(report.Frames) != 3 {
		t.Fatalf("got %d frames, want 3", len(report.Frames))
	}
	for _, frame := range report.Frames {
		if !frame.Complete {
			t.Fatalf("frame is incomplete: %+v", frame)
		}
	}
	if findIssue(report, IssueTruncatedMetadata) == nil {
		t.Fatal("expected truncated metadata warning")
	}

	prefix, err := RebuildPlayablePrefix(slices)
	if err != nil {
		t.Fatal(err)
	}
	if prefix.FrameCount != 3 || prefix.LastFrameID != "frame-2" {
		t.Fatalf("unexpected prefix summary: %+v", prefix)
	}

	clean := Analyze(prefix.Data)
	if clean.FirstBreak != nil || len(clean.Frames) != 3 {
		t.Fatalf("clean prefix mismatch: break=%+v frames=%d", clean.FirstBreak, len(clean.Frames))
	}
	for _, frame := range clean.Frames {
		if !frame.Complete {
			t.Fatalf("prefix frame incomplete: %+v", frame)
		}
	}
	if findIssue(clean, IssueTruncatedMetadata) != nil || findIssue(clean, IssueDuplicateTileGroup) != nil {
		t.Fatal("prefix still contains the damaged metadata/duplicate tile group")
	}
}

func damagedSlices(f *fixedFixture) []NetworkSlice {
	return []NetworkSlice{
		{ID: "s0", Data: f.preamble},
		{ID: "s1", Data: f.frames[0].header},
		{ID: "s2", Data: f.frames[0].groups[0]},
		{ID: "s3", Data: f.frames[0].groups[1]},
		{ID: "s4", Data: f.frames[0].groups[1]},
		{ID: "s5", Data: truncatedMetadataOBU()},
		{ID: "s6", Data: f.frames[1].temporal},
		{ID: "s7", Data: f.frames[1].header},
		{ID: "s8", Data: f.frames[1].groups[0]},
	}
}

func metadataOnlySlices(f *fixedFixture) []NetworkSlice {
	slices := damagedSlices(f)
	slices = append(slices, NetworkSlice{ID: "s9", Data: f.frames[1].groups[1]})
	slices = append(slices, NetworkSlice{ID: "s10", Data: f.frames[2].temporal})
	slices = append(slices, NetworkSlice{ID: "s11", Data: f.frames[2].header})
	for i, group := range f.frames[2].groups {
		slices = append(slices, NetworkSlice{ID: fmt.Sprintf("s12-%d", i), Data: group})
	}
	return slices
}

func findIssue(report *Report, kind IssueKind) *Issue {
	for i := range report.Issues {
		if report.Issues[i].Kind == kind {
			return &report.Issues[i]
		}
	}
	return nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func dependsOnAll(values []string, wants ...string) bool {
	for _, want := range wants {
		if !containsString(values, want) {
			return false
		}
	}
	return true
}
