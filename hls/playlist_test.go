package hls_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"scte35planner/hls"
	"scte35planner/internal/testutil"
)

func TestParsePlaylistAssociatesCueWithNextSegment(t *testing.T) {
	pts := uint64(12 * 90000)
	duration := uint64(12 * 90000)
	raw := base64.StdEncoding.EncodeToString(testutil.BuildCue(testutil.CueOptions{
		EventID:  1001,
		PTS:      &pts,
		Duration: &duration,
	}))
	playlistText := fmt.Sprintf(`#EXTM3U
#EXT-X-VERSION:3
#EXT-X-TARGETDURATION:6
#EXT-X-MEDIA-SEQUENCE:50
#EXTINF:6.0,
seg50.ts
#EXTINF:6.0,
seg51.ts
#EXT-OATCLS-SCTE35:%s
#EXT-X-CUE-OUT:12.0
#EXTINF:6.0,
seg52.ts
#EXTINF:6.0,
seg53.ts
#EXT-X-CUE-IN
#EXTINF:6.0,
seg54.ts
`, raw)

	playlist, err := hls.ParsePlaylist(strings.NewReader(playlistText))
	if err != nil {
		t.Fatalf("ParsePlaylist() error = %v", err)
	}
	if len(playlist.Segments) != 5 {
		t.Fatalf("segments = %d, want 5", len(playlist.Segments))
	}
	if len(playlist.Cues) != 3 {
		t.Fatalf("cues = %d, want 3", len(playlist.Cues))
	}
	if playlist.MediaSequence != 50 || playlist.Segments[2].MediaSequence != 52 {
		t.Fatalf("media sequence = %d/%d, want 50/52",
			playlist.MediaSequence, playlist.Segments[2].MediaSequence)
	}
	if playlist.Segments[2].Start != 12 || playlist.Segments[2].End != 18 {
		t.Fatalf("segment 2 timing = [%v,%v], want [12,18]",
			playlist.Segments[2].Start, playlist.Segments[2].End)
	}
	out := playlist.Cues[1]
	if out.Type != hls.CueOut || out.SegmentIndex != 2 || out.PlaylistTime != 12 {
		t.Fatalf("CUE-OUT = %+v, want type cue-out at segment 2/12s", out)
	}
	if !out.HasDuration || out.Duration != 12 {
		t.Fatalf("CUE-OUT duration = (%v, %v), want 12s", out.Duration, out.HasDuration)
	}
	if playlist.Cues[0].SCTE35 == nil || playlist.Cues[0].SCTE35.PTSAdjustment != 0 {
		t.Fatal("OATCLS SCTE-35 cue was not decoded")
	}
	if playlist.Cues[2].Type != hls.CueIn || playlist.Cues[2].SegmentIndex != 4 {
		t.Fatalf("CUE-IN = %+v, want segment 4", playlist.Cues[2])
	}
}

func TestParseCueOutAttributes(t *testing.T) {
	pts := uint64(90000)
	duration := uint64(30 * 90000)
	raw := base64.StdEncoding.EncodeToString(testutil.BuildCue(testutil.CueOptions{
		EventID:  7,
		PTS:      &pts,
		Duration: &duration,
	}))
	tag, ok := hls.ParseCueTag(`#EXT-X-CUE-OUT:DURATION=30,SCTE35="` + raw + `"`)
	if !ok {
		t.Fatal("ParseCueTag() did not recognize CUE-OUT")
	}
	if !tag.HasDuration || tag.Duration != 30 {
		t.Fatalf("duration = (%v, %v), want 30s", tag.Duration, tag.HasDuration)
	}
	if tag.SCTE35 == nil || tag.SCTE35.SpliceEventID == nil || *tag.SCTE35.SpliceEventID != 7 {
		t.Fatal("inline SCTE35 attribute was not decoded")
	}
}

func TestIgnoreMasterPlaylistVariants(t *testing.T) {
	playlist, err := hls.ParsePlaylist(strings.NewReader(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=1000000
low/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2000000
high/index.m3u8
`))
	if err == nil || playlist != nil {
		t.Fatalf("ParsePlaylist() = (%v, %v), want a no-segments error", playlist, err)
	}
}
