package planner_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"scte35planner/hls"
	"scte35planner/internal/testutil"
	"scte35planner/planner"
)

func TestExactBoundaryIncludesPTSAdjustmentWithoutOffByOne(t *testing.T) {
	pts := uint64(6 * 90000)
	adjustment := uint64(12 * 90000)
	duration := uint64(6 * 90000)
	raw := cueBase64(testutil.CueOptions{
		EventID:       101,
		PTS:           &pts,
		PTSAdjustment: adjustment,
		Duration:      &duration,
	})
	playlist := parsePlaylist(t, fmt.Sprintf(`#EXTM3U
#EXT-X-TARGETDURATION:6
#EXTINF:6,
s0.ts
#EXTINF:6,
s1.ts
#EXTINF:6,
s2.ts
#EXT-X-CUE-OUT:6
#EXT-OATCLS-SCTE35:%s
#EXTINF:6,
s3.ts
#EXTINF:6,
s4.ts
#EXTINF:6,
s5.ts
#EXTINF:6,
s6.ts
`, raw))

	schedule, err := planner.Build(playlist, planner.Options{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(schedule.AdBreaks) != 1 {
		t.Fatalf("ad breaks = %d, want 1", len(schedule.AdBreaks))
	}
	ad := schedule.AdBreaks[0]
	assertEqual(t, "cue time", ad.CueTime, 18)
	assertEqual(t, "ad start", ad.AdStart, 18)
	assertEqual(t, "ad start segment", float64(ad.AdStartSegment), 3)
	assertEqual(t, "program resume", ad.ProgramResume, 24)
	assertEqual(t, "resume segment", float64(ad.ResumeSegment), 4)
	assertEqual(t, "start correction", ad.StartCorrection, 0)
	assertEqual(t, "pts_adjustment", float64(ad.PTSAdjustment), float64(adjustment))
}

func TestExplicitCueInWinsAndReportsDurationMismatch(t *testing.T) {
	pts := uint64(12 * 90000)
	duration := uint64(18 * 90000)
	raw := cueBase64(testutil.CueOptions{
		EventID:  102,
		PTS:      &pts,
		Duration: &duration,
	})
	playlist := parsePlaylist(t, fmt.Sprintf(`#EXTM3U
#EXT-OATCLS-SCTE35:%s
#EXT-X-CUE-OUT:18
#EXTINF:6,
s0.ts
#EXTINF:6,
s1.ts
#EXTINF:6,
s2.ts
#EXTINF:6,
s3.ts
#EXT-X-CUE-IN
#EXTINF:6,
s4.ts
#EXTINF:6,
s5.ts
`, raw))

	schedule, err := planner.Build(playlist, planner.Options{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	ad := schedule.AdBreaks[0]
	assertEqual(t, "ad start", ad.AdStart, 12)
	assertEqual(t, "program resume", ad.ProgramResume, 24)
	assertEqual(t, "resume segment", float64(ad.ResumeSegment), 4)
	if !ad.ExplicitCueIn {
		t.Fatal("explicit CUE-IN was not used")
	}
	assertEqual(t, "duration mismatch", ad.EndMismatch, 6)
	if len(schedule.Warnings) == 0 {
		t.Fatal("expected a CUE-IN/duration mismatch warning")
	}
}

func TestDuplicateEventIDDoesNotCutInTwice(t *testing.T) {
	duration := uint64(12 * 90000)
	firstPTS := uint64(12 * 90000)
	repeatPTS := uint64(18 * 90000)
	first := cueBase64(testutil.CueOptions{
		EventID:  777,
		PTS:      &firstPTS,
		Duration: &duration,
	})
	repeat := cueBase64(testutil.CueOptions{
		EventID:  777,
		PTS:      &repeatPTS,
		Duration: &duration,
	})
	playlist := parsePlaylist(t, fmt.Sprintf(`#EXTM3U
#EXTINF:6,
s0.ts
#EXTINF:6,
s1.ts
#EXT-X-CUE-OUT:12
#EXT-OATCLS-SCTE35:%s
#EXTINF:6,
s2.ts
#EXT-X-CUE-OUT:12
#EXT-OATCLS-SCTE35:%s
#EXTINF:6,
s3.ts
#EXTINF:6,
s4.ts
#EXTINF:6,
s5.ts
`, first, repeat))

	schedule, err := planner.Build(playlist, planner.Options{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(schedule.AdBreaks) != 1 {
		t.Fatalf("ad breaks = %d, want 1", len(schedule.AdBreaks))
	}
	if len(schedule.Actions) != 2 {
		t.Fatalf("actions = %d, want exactly one start/resume pair", len(schedule.Actions))
	}
	if len(schedule.Duplicates) != 1 || schedule.Duplicates[0].RepeatSegIdx != 3 {
		t.Fatalf("duplicates = %+v, want repeat at segment 3", schedule.Duplicates)
	}
	assertEqual(t, "ad start", schedule.AdBreaks[0].AdStart, 12)
	assertEqual(t, "program resume", schedule.AdBreaks[0].ProgramResume, 24)
}

func TestDurationUsesNextBoundaryAtOrAfterEnd(t *testing.T) {
	pts := uint64(12 * 90000)
	duration := uint64(13 * 90000)
	raw := cueBase64(testutil.CueOptions{
		EventID:  103,
		PTS:      &pts,
		Duration: &duration,
	})
	playlist := parsePlaylist(t, fmt.Sprintf(`#EXTM3U
#EXTINF:6,
s0.ts
#EXTINF:6,
s1.ts
#EXT-X-CUE-OUT:13
#EXT-OATCLS-SCTE35:%s
#EXTINF:6,
s2.ts
#EXTINF:6,
s3.ts
#EXTINF:6,
s4.ts
#EXTINF:6,
s5.ts
`, raw))

	schedule, err := planner.Build(playlist, planner.Options{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	ad := schedule.AdBreaks[0]
	assertEqual(t, "requested end", ad.RequestedEnd, 25)
	assertEqual(t, "program resume", ad.ProgramResume, 30)
	assertEqual(t, "resume correction", ad.ResumeCorrection, 5)
}

func TestSegmentationIDDeduplicatesAcrossSpliceEventForms(t *testing.T) {
	duration := uint64(12 * 90000)
	firstPTS := uint64(12 * 90000)
	repeatPTS := uint64(18 * 90000)
	segmentationID := uint32(9001)
	first := cueBase64(testutil.CueOptions{
		EventID:          888,
		PTS:              &firstPTS,
		Duration:         &duration,
		SegmentationID:   &segmentationID,
		SegmentationType: 0x34,
	})
	repeat := cueBase64(testutil.CueOptions{
		CommandType:          0x06,
		PTS:                  &repeatPTS,
		SegmentationID:       &segmentationID,
		SegmentationDuration: &duration,
		SegmentationType:     0x34,
	})
	playlist := parsePlaylist(t, fmt.Sprintf(`#EXTM3U
#EXTINF:6,
s0.ts
#EXTINF:6,
s1.ts
#EXT-X-CUE-OUT:12
#EXT-OATCLS-SCTE35:%s
#EXTINF:6,
s2.ts
#EXT-OATCLS-SCTE35:%s
#EXTINF:6,
s3.ts
#EXTINF:6,
s4.ts
#EXTINF:6,
s5.ts
`, first, repeat))

	schedule, err := planner.Build(playlist, planner.Options{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(schedule.AdBreaks) != 1 {
		t.Fatalf("ad breaks = %d, want 1", len(schedule.AdBreaks))
	}
	if len(schedule.Duplicates) != 1 || schedule.Duplicates[0].RepeatSegIdx != 3 {
		t.Fatalf("duplicates = %+v, want repeat at segment 3", schedule.Duplicates)
	}
}

func cueBase64(options testutil.CueOptions) string {
	return base64.StdEncoding.EncodeToString(testutil.BuildCue(options))
}

func parsePlaylist(t *testing.T, value string) *hls.Playlist {
	t.Helper()
	playlist, err := hls.ParsePlaylist(strings.NewReader(value))
	if err != nil {
		t.Fatalf("ParsePlaylist() error = %v", err)
	}
	return playlist
}

func assertEqual(t *testing.T, label string, got, want float64) {
	t.Helper()
	const epsilon = 1e-9
	if got < want-epsilon || got > want+epsilon {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
}
