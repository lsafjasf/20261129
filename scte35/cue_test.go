package scte35_test

import (
	"encoding/base64"
	"testing"

	"scte35planner/internal/testutil"
	"scte35planner/scte35"
)

func TestParseSpliceInsertAndAdjustment(t *testing.T) {
	pts := uint64(6 * 90000)
	adjustment := uint64(6 * 90000)
	duration := uint64(12 * 90000)
	segmentationID := uint32(9001)
	data := testutil.BuildCue(testutil.CueOptions{
		EventID:          42,
		PTS:              &pts,
		PTSAdjustment:    adjustment,
		Duration:         &duration,
		SegmentationID:   &segmentationID,
		SegmentationType: 0x34,
	})

	cue, err := scte35.Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cue.SpliceEventID == nil || *cue.SpliceEventID != 42 {
		t.Fatalf("splice event ID = %v, want 42", cue.SpliceEventID)
	}
	if cue.PTSAdjustment != adjustment {
		t.Fatalf("pts_adjustment = %d, want %d", cue.PTSAdjustment, adjustment)
	}
	adjusted, ok := cue.AdjustedPTS()
	if !ok || adjusted != 12*90000 {
		t.Fatalf("adjusted PTS = (%d, %v), want 1080000", adjusted, ok)
	}
	seconds, ok := cue.DurationSeconds()
	if !ok || seconds != 12 {
		t.Fatalf("duration = (%v, %v), want 12s", seconds, ok)
	}
	if cue.SegmentationID == nil || *cue.SegmentationID != segmentationID {
		t.Fatalf("segmentation ID = %v, want %d", cue.SegmentationID, segmentationID)
	}
	if cue.SegmentationType == nil || *cue.SegmentationType != 0x34 {
		t.Fatalf("segmentation type = %v, want 0x34", cue.SegmentationType)
	}

	encoded := base64.StdEncoding.EncodeToString(data)
	decoded, err := scte35.DecodeCue(encoded)
	if err != nil {
		t.Fatalf("DecodeCue() error = %v", err)
	}
	if decoded.CRC32 != cue.CRC32 || decoded.PTSAdjustment != adjustment {
		t.Fatal("base64 round trip changed cue fields")
	}
}

func TestAdjustedPTSWrapsAt33Bits(t *testing.T) {
	pts := uint64(1)
	data := testutil.BuildCue(testutil.CueOptions{
		EventID:       43,
		PTS:           &pts,
		PTSAdjustment: scte35.PTSPeriod - 1,
	})
	cue, err := scte35.Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	adjusted, ok := cue.AdjustedPTS()
	if !ok || adjusted != 0 {
		t.Fatalf("adjusted PTS = (%d, %v), want 0", adjusted, ok)
	}
}

func TestTimeSignalFallsBackToSegmentationDuration(t *testing.T) {
	pts := uint64(3 * 90000)
	segmentDuration := uint64(15 * 90000)
	segmentationID := uint32(501)
	data := testutil.BuildCue(testutil.CueOptions{
		CommandType:          0x06,
		PTS:                  &pts,
		SegmentationID:       &segmentationID,
		SegmentationDuration: &segmentDuration,
		SegmentationType:     0x34,
	})

	cue, err := scte35.Parse(data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cue.SpliceEventID != nil {
		t.Fatalf("splice event ID = %v, want nil for time_signal", cue.SpliceEventID)
	}
	id, ok := cue.AdID()
	if !ok || id != segmentationID {
		t.Fatalf("AdID() = (%d, %v), want %d", id, ok, segmentationID)
	}
	duration, ok := cue.DurationSeconds()
	if !ok || duration != 15 {
		t.Fatalf("duration = (%v, %v), want 15s", duration, ok)
	}
}

func TestRejectsTruncatedCue(t *testing.T) {
	data := testutil.BuildCue(testutil.CueOptions{EventID: 1})
	if _, err := scte35.Parse(data[:len(data)-2]); err == nil {
		t.Fatal("Parse() accepted truncated section")
	}
}
