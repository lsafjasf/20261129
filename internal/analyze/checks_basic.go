package analyze

import (
	"fmt"

	"bluraybranch/internal/model"
)

// checkEntryBounds flags entries whose IN point cannot be satisfied by the
// clip's audio: either the entry itself is outside the audio extent, or the
// decoder cannot preroll enough frames inside the clip. Both produce
// truncation (missing leading samples) after the switch.
func (a *Analyzer) checkEntryBounds(e entry) {
	clip := a.clips[e.clipID]
	if e.inPTS >= e.outPTS {
		a.add(Finding{
			Severity:   SeverityError,
			Kind:       "zero_length_item",
			Message:    fmt.Sprintf("playlist %s item %d: IN >= OUT, the item presents no media", e.playlistID, e.itemIndex),
			PlaylistID: e.playlistID,
			ItemIndex:  e.itemIndex,
			ClipID:     e.clipID,
		})
	}
	if e.inPTS < clip.VideoStartPTS || e.outPTS > clip.VideoEndPTS {
		a.add(Finding{
			Severity: SeverityError,
			Kind:     "entry_outside_video",
			Message: fmt.Sprintf("playlist %s item %d: item window [%d,%d) exceeds clip %q video extent [%d,%d)",
				e.playlistID, e.itemIndex, e.inPTS, e.outPTS, e.clipID, clip.VideoStartPTS, clip.VideoEndPTS),
			PlaylistID: e.playlistID,
			ItemIndex:  e.itemIndex,
			ClipID:     e.clipID,
		})
	}
	for _, es := range e.streams {
		if !es.framed {
			continue
		}
		loc := func(kind, msg string, dur int64) Finding {
			return Finding{
				Severity:    SeverityError,
				Kind:        kind,
				Message:     msg,
				PlaylistID:  e.playlistID,
				ItemIndex:   e.itemIndex,
				ClipID:      e.clipID,
				AudioPID:    es.pid,
				Duration90k: dur,
			}
		}
		// Entry point beyond the last audio frame: nothing to present.
		if e.inPTS >= es.lastFrameEndPTS {
			a.add(loc("entry_past_audio_end",
				fmt.Sprintf("playlist %s item %d pid %d: IN pts %d is at/after last audio frame end %d; leading audio is truncated",
					e.playlistID, e.itemIndex, es.pid, e.inPTS, es.lastFrameEndPTS),
				es.lastFrameEndPTS-e.inPTS))
			continue
		}
		// IN point falls before any decodable frame.
		if e.inPTS < es.firstFramePTS {
			missing := es.firstFramePTS - e.inPTS
			a.add(loc("entry_before_audio_start",
				fmt.Sprintf("playlist %s item %d pid %d: IN pts %d precedes first audio frame pts %d by %.2f ms; leading samples cannot be synthesized",
					e.playlistID, e.itemIndex, es.pid, e.inPTS, es.firstFramePTS, ms(missing)),
				missing))
		}
		// Preroll underflow: frames required to prime the decoder are missing
		// from the clip. Entering on the clip's first frame is the normal
		// disc-start case: the missing priming frames are the encoder delay,
		// which every player handles by producing silence for the first
		// frame. It only becomes a real truncation when the entry frame is a
		// later frame whose preceding frames ought to exist in the same clip
		// but do not.
		if es.prerollStart < es.firstFramePTS && !es.clipStartEntry {
			shortfall := es.firstFramePTS - es.prerollStart
			a.add(loc("preroll_underflow",
				fmt.Sprintf("playlist %s item %d pid %d: IN frame (index %d) needs %d preroll frame(s) starting at pts %d, but clip audio begins at %d; %.2f ms of leading audio is truncated",
					e.playlistID, e.itemIndex, es.pid, es.frameIndex, es.prerollFrames, es.prerollStart, es.firstFramePTS, ms(shortfall)),
				shortfall))
		}
		// Sub-frame entry: the player must discard the partial leading frame.
		if es.subFrameResidual != 0 {
			droppedSamples := (es.subFrameResidual*int64(a.sampleRate(e.clipID, es.pid)) + (int64(model.Ticks90k) / 2)) / int64(model.Ticks90k)
			a.add(Finding{
				Severity: SeverityWarning,
				Kind:     "subframe_entry",
				Message: fmt.Sprintf("playlist %s item %d pid %d: IN pts %d is %d ticks (%.2f ms) after frame boundary %d; %d sample(s) must be discarded or the first frame is truncated",
					e.playlistID, e.itemIndex, es.pid, e.inPTS, es.subFrameResidual, ms(es.subFrameResidual),
					es.alignedStart, droppedSamples),
				PlaylistID:  e.playlistID,
				ItemIndex:   e.itemIndex,
				ClipID:      e.clipID,
				AudioPID:    es.pid,
				Duration90k: es.subFrameResidual,
			})
		}
	}
}

func (a *Analyzer) sampleRate(clipID string, pid uint16) int {
	for _, s := range a.clips[clipID].Audio {
		if s.PID == pid {
			return s.SampleRateHz
		}
	}
	return model.Ticks90k
}

// checkSegmentReuse indexes every clip referenced by more than one play item
// (or more than once inside a playlist). These are the seamless-branch shared
// segments whose switch points are then compared pairwise.
func (a *Analyzer) checkSegmentReuse(entries []entry) {
	used := make(map[string][]entry)
	for _, e := range entries {
		used[e.clipID] = append(used[e.clipID], e)
	}
	clipIDs := make([]string, 0, len(used))
	for id := range used {
		clipIDs = append(clipIDs, id)
	}
	sortStrings(clipIDs)
	for _, id := range clipIDs {
		es := used[id]
		if len(es) < 2 {
			continue
		}
		playlists := distinctPlaylistIDs(es)
		a.add(Finding{
			Severity: SeverityInfo,
			Kind:     "shared_segment",
			Message: fmt.Sprintf("clip %q is reused by %d play item(s) across %d playlist(s): branch switches into this clip are compared below",
				id, len(es), len(playlists)),
			ClipID: id,
		})
	}
}

func distinctPlaylistIDs(es []entry) []string {
	seen := make(map[string]bool)
	var out []string
	for _, e := range es {
		if !seen[e.playlistID] {
			seen[e.playlistID] = true
			out = append(out, e.playlistID)
		}
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	// tiny helper to avoid importing sort in every file.
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}
