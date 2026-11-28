package analyze

import "fmt"

// checkSharedClipSwitches compares every pair of play items that enter the
// same clip. On a seamless branch the player can switch between two playlists
// at the same presentation time; if the two IN points resolve to different
// decode starts or different sub-frame discards, the switch either repeats
// samples (duplication) or drops them (truncation).
func (a *Analyzer) checkSharedClipSwitches(entries []entry) {
	byClip := make(map[string][]entry)
	for _, e := range entries {
		byClip[e.clipID] = append(byClip[e.clipID], e)
	}
	clipIDs := make([]string, 0, len(byClip))
	for id := range byClip {
		clipIDs = append(clipIDs, id)
	}
	sortStrings(clipIDs)
	for _, clipID := range clipIDs {
		group := byClip[clipID]
		if len(group) < 2 {
			continue
		}
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				a.compareEntries(group[i], group[j])
			}
		}
	}
}

func (a *Analyzer) compareEntries(x, y entry) {
	for k := range x.streams {
		xs, ys := x.streams[k], y.streams[k]
		if xs.pid != ys.pid || !xs.framed {
			continue
		}
		a.comparePreroll(x, y, xs, ys)
		a.compareSubFrame(x, y, xs, ys)
	}
}

// comparePreroll checks the decode windows. Decoding must begin at
// prerollStart for both entries. When the later entry's presentation start is
// reached while the earlier entry's preroll region is still being decoded,
// a naive/muxed switch presents the overlap twice.
func (a *Analyzer) comparePreroll(x, y entry, xs, ys entryStream) {
	// order the two entries by presentation start
	early, late := x, y
	earlyS, lateS := xs, ys
	if y.inPTS < x.inPTS {
		early, late = y, x
		earlyS, lateS = ys, xs
	}
	if late.inPTS == early.inPTS {
		// Same IN pts: any preroll disagreement is a residual/frame issue
		// handled elsewhere.
		return
	}

	// The late branch must start decoding at lateS.prerollStart so its entry
	// frame is primed. Every frame from that point up to late.inPTS is
	// preroll: it must be decoded but not presented. The early branch
	// presents its own aligned entry frame and everything after it, so the
	// portion of the late preroll that starts at/after the early presented
	// region is media the early branch already played. A switch that
	// re-presents the late preroll therefore duplicates that overlap.
	earlyPresentStart := earlyS.alignedStart
	duplicateStart := max64(lateS.prerollStart, earlyPresentStart)
	presentedOverlap := late.inPTS - duplicateStart
	if presentedOverlap <= 0 {
		return
	}
	severity := SeverityError
	if !early.seamless || !late.seamless {
		severity = SeverityWarning
	}
	a.add(Finding{
		Severity: severity,
		Kind:     "preroll_overlap_duplication",
		Message: fmt.Sprintf("clip %q pid %d: switch %s[item %d] -> %s[item %d] requires %.2f ms of preroll (decode from pts %d) that the earlier branch already presented from pts %d; re-presenting it duplicates audio",
			x.clipID, xs.pid, early.playlistID, early.itemIndex, late.playlistID, late.itemIndex,
			ms(presentedOverlap), lateS.prerollStart, earlyPresentStart),
		PlaylistID:   early.playlistID,
		ItemIndex:    early.itemIndex,
		ClipID:       x.clipID,
		AudioPID:     xs.pid,
		ToPlaylistID: late.playlistID,
		Duration90k:  presentedOverlap,
	})
}

// compareSubFrame checks two entries whose IN points fall at different
// offsets inside an audio frame. The player discards subFrameResidual samples
// at each entry; mismatched discards between branches cause one branch to
// present samples the other dropped.
func (a *Analyzer) compareSubFrame(x, y entry, xs, ys entryStream) {
	if xs.alignedStart == ys.alignedStart && xs.subFrameResidual == ys.subFrameResidual {
		return
	}
	diff := xs.subFrameResidual - ys.subFrameResidual
	severity := SeverityError
	if !x.seamless || !y.seamless {
		severity = SeverityWarning
	}
	if xs.frameIndex != ys.frameIndex {
		frameDelta := xs.frameIndex - ys.frameIndex
		if frameDelta < 0 {
			frameDelta = -frameDelta
		}
		a.add(Finding{
			Severity: severity,
			Kind:     "frame_boundary_mismatch",
			Message: fmt.Sprintf("clip %q pid %d: entry %s[item %d] uses frame #%d (pts %d) while %s[item %d] uses frame #%d (pts %d): %d frame(s), %.2f ms apart; a branch switch truncates one side and re-decodes the other",
				x.clipID, xs.pid, x.playlistID, x.itemIndex, xs.frameIndex, xs.alignedStart,
				y.playlistID, y.itemIndex, ys.frameIndex, ys.alignedStart,
				frameDelta, ms(frameDelta*xs.frameDuration)),
			PlaylistID:   x.playlistID,
			ItemIndex:    x.itemIndex,
			ClipID:       x.clipID,
			AudioPID:     xs.pid,
			ToPlaylistID: y.playlistID,
			Duration90k:  frameDelta * xs.frameDuration,
		})
		return
	}
	if diff == 0 {
		return
	}
	if diff > 0 {
		a.add(Finding{
			Severity: severity,
			Kind:     "subframe_discard_mismatch_truncation",
			Message: fmt.Sprintf("clip %q pid %d: %s[item %d] discards %d ticks but %s[item %d] discards %d ticks; switching to the first branch loses %.2f ms of samples the other branch presents",
				x.clipID, xs.pid, x.playlistID, x.itemIndex, xs.subFrameResidual,
				y.playlistID, y.itemIndex, ys.subFrameResidual, ms(diff)),
			PlaylistID:   x.playlistID,
			ItemIndex:    x.itemIndex,
			ClipID:       x.clipID,
			AudioPID:     xs.pid,
			ToPlaylistID: y.playlistID,
			Duration90k:  diff,
		})
	} else {
		a.add(Finding{
			Severity: severity,
			Kind:     "subframe_discard_mismatch_duplication",
			Message: fmt.Sprintf("clip %q pid %d: %s[item %d] discards %d ticks but %s[item %d] discards %d ticks; switching to the first branch repeats %.2f ms of samples the other branch had dropped",
				x.clipID, xs.pid, x.playlistID, x.itemIndex, xs.subFrameResidual,
				y.playlistID, y.itemIndex, ys.subFrameResidual, ms(-diff)),
			PlaylistID:   x.playlistID,
			ItemIndex:    x.itemIndex,
			ClipID:       x.clipID,
			AudioPID:     xs.pid,
			ToPlaylistID: y.playlistID,
			Duration90k:  -diff,
		})
	}
}

// checkIntraPlaylistSwitches checks adjacent play items inside one playlist:
// the end of one item and the IN point of the next must not leave a gap
// (truncation) or an overlap (duplication) on the shared presentation
// timeline.
func (a *Analyzer) checkIntraPlaylistSwitches(entries []entry) {
	byPL := make(map[string][]entry)
	var order []string
	for _, e := range entries {
		if _, ok := byPL[e.playlistID]; !ok {
			order = append(order, e.playlistID)
		}
		byPL[e.playlistID] = append(byPL[e.playlistID], e)
	}
	sortStrings(order)
	for _, plID := range order {
		items := byPL[plID]
		for i := 0; i+1 < len(items); i++ {
			a.checkTimelineJoin(items[i], items[i+1])
		}
	}
}

func (a *Analyzer) checkTimelineJoin(prev, next entry) {
	// Same clip reused back-to-back: compare actual 90 kHz PTS directly.
	if prev.clipID == next.clipID {
		gap := next.inPTS - prev.outPTS
		switch {
		case gap > 0:
			a.add(Finding{
				Severity:    SeverityError,
				Kind:        "timeline_gap_truncation",
				Message:     fmt.Sprintf("playlist %s: item %d -> %d inside clip %q leaves a %.2f ms gap; audio between pts %d and %d is dropped", prev.playlistID, prev.itemIndex, next.itemIndex, prev.clipID, ms(gap), prev.outPTS, next.inPTS),
				PlaylistID:  prev.playlistID,
				ItemIndex:   next.itemIndex,
				ClipID:      prev.clipID,
				Duration90k: gap,
			})
		case gap < 0:
			a.add(Finding{
				Severity:    SeverityError,
				Kind:        "timeline_overlap_duplication",
				Message:     fmt.Sprintf("playlist %s: item %d -> %d inside clip %q overlap by %.2f ms; audio between pts %d and %d is presented twice", prev.playlistID, prev.itemIndex, next.itemIndex, prev.clipID, ms(-gap), next.inPTS, prev.outPTS),
				PlaylistID:  prev.playlistID,
				ItemIndex:   next.itemIndex,
				ClipID:      prev.clipID,
				Duration90k: -gap,
			})
		}
		return
	}
	// Different clips: each side must independently have enough preroll
	// (covered by checkEntryBounds). Here we verify frame alignment of the
	// join on the matching audio pid.
	for k := range prev.streams {
		ps, ns := prev.streams[k], next.streams[k]
		if ps.pid != ns.pid || !ps.framed || !ns.framed {
			continue
		}
		if ns.subFrameResidual != 0 && next.seamless {
			a.add(Finding{
				Severity:    SeverityWarning,
				Kind:        "cross_clip_subframe_entry",
				Message:     fmt.Sprintf("playlist %s: seamless join into item %d (clip %q) pid %d starts %d ticks (%.2f ms) inside a frame; the partial frame is truncated unless samples are re-timed", prev.playlistID, next.itemIndex, next.clipID, ns.pid, ns.subFrameResidual, ms(ns.subFrameResidual)),
				PlaylistID:  prev.playlistID,
				ItemIndex:   next.itemIndex,
				ClipID:      next.clipID,
				AudioPID:    ns.pid,
				Duration90k: ns.subFrameResidual,
			})
		}
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
