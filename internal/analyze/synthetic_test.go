package analyze

import (
	"testing"

	"bluraybranch/internal/model"
)

const frameDur = 2880 // AC3 48kHz, 1536 samples -> 32 ms in 90 kHz ticks

func ac3Clip(id string, start, end int64) model.Clip {
	return model.Clip{
		ID:            id,
		VideoStartPTS: start,
		VideoEndPTS:   end,
		Audio: []model.AudioStream{{
			PID:             1100,
			Codec:           "ac3",
			SampleRateHz:    48000,
			SamplesPerFrame: 1536,
			PrerollFrames:   1,
			FirstFramePTS:   start,
			LastFrameEndPTS: end,
		}},
	}
}

func TestPrerollUnderflowOnMidClipEntry(t *testing.T) {
	// Clip video starts at 0, but its audio track only begins at frame #12.
	// Entering at frame #10 requires preroll frame #9, which is missing.
	clip := ac3Clip("X.m2ts", 0, frameDur*100)
	clip.Audio[0].FirstFramePTS = frameDur * 12
	m := model.Manifest{
		Clips: []model.Clip{clip},
		Playlists: []model.Playlist{{
			ID:    "p.mpls",
			Items: []model.PlayItem{{ClipID: "X.m2ts", InTime: frameDur * 10 / 2, OutTime: frameDur * 20 / 2, Seamless: true}},
		}},
	}
	got := kinds(analyze(t, m))
	if got["preroll_underflow"] != 1 {
		t.Fatalf("expected 1 preroll_underflow, got %v", got)
	}
}

func TestDiscStartEntryIsNotUnderflow(t *testing.T) {
	m := model.Manifest{
		Clips: []model.Clip{ac3Clip("X.m2ts", 0, frameDur*100)},
		Playlists: []model.Playlist{{
			ID:    "p.mpls",
			Items: []model.PlayItem{{ClipID: "X.m2ts", InTime: 0, OutTime: frameDur * 20 / 2, Seamless: true}},
		}},
	}
	got := kinds(analyze(t, m))
	if got["preroll_underflow"] != 0 {
		t.Fatalf("disc-start entry must not report underflow, got %v", got)
	}
}

func TestSubFrameDiscardMismatch(t *testing.T) {
	clip := ac3Clip("X.m2ts", 0, frameDur*100)
	m := model.Manifest{
		Clips: []model.Clip{clip},
		Playlists: []model.Playlist{
			{
				ID: "a.mpls",
				Items: []model.PlayItem{{
					ClipID: "X.m2ts", InTime: (frameDur*5 + 1000) / 2, OutTime: frameDur * 20 / 2, Seamless: true,
				}},
			},
			{
				ID: "b.mpls",
				Items: []model.PlayItem{{
					ClipID: "X.m2ts", InTime: (frameDur*5 + 2000) / 2, OutTime: frameDur * 20 / 2, Seamless: true,
				}},
			},
		},
	}
	got := kinds(analyze(t, m))
	if got["subframe_discard_mismatch_duplication"]+got["subframe_discard_mismatch_truncation"] != 1 {
		t.Fatalf("expected exactly one subframe discard mismatch, got %v", got)
	}
}

func TestValidationRejectsBadManifest(t *testing.T) {
	m := model.Manifest{
		Clips: []model.Clip{{ID: "X.m2ts", VideoStartPTS: 100, VideoEndPTS: 0}},
		Playlists: []model.Playlist{{
			ID:    "p.mpls",
			Items: []model.PlayItem{{ClipID: "X.m2ts"}},
		}},
	}
	if _, err := New(m); err == nil {
		t.Fatal("expected validation error for inverted video extent")
	}
}
