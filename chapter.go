package bdav

import "fmt"

// ChapterOptions controls chapter-to-AU resolution.
type ChapterOptions struct {
	// PID overrides primary-video PID selection.
	PID uint16
	// TimestampTolerance90 is the maximum EP-map/PES PTS difference accepted
	// without marking a mapping as corrected.
	TimestampTolerance90 int64
}

// ResolveChapters maps chapter marks to source packets. The mark time is in
// the clip's 45 kHz presentation clock. If the CLPI EP-map is absent or the
// target is outside its range, resolution fails; it never substitutes SPN 0.
func ResolveChapters(clpi *CLPI, clip *ClipIndex, marks []ClipMark, opts ChapterOptions) (*ChapterReport, error) {
	report := &ChapterReport{Valid: true}
	if len(clpi.EPStreams) == 0 {
		err := fmt.Errorf("%w: CLPI contains no EP-map", ErrEPMapMissing)
		report.add(Issue{Severity: SeverityError, Code: "chapter_ep_map_missing", Message: err.Error()})
		return report, err
	}
	pid := opts.PID
	if pid == 0 {
		var err error
		pid, err = clpi.PrimaryVideoPID()
		if err != nil {
			report.add(Issue{Severity: SeverityError, Code: "chapter_pid_missing", Message: err.Error()})
			return report, err
		}
	}
	ep, err := clpi.EPStreamForPID(pid)
	if err != nil {
		report.add(Issue{
			Severity: SeverityError, Code: "chapter_ep_map_missing",
			PID: uint16Ptr(pid), Message: fmt.Sprintf("cannot resolve chapter for PID %d: %v", pid, err),
		})
		return report, err
	}
	if opts.TimestampTolerance90 <= 0 {
		opts.TimestampTolerance90 = DefaultVerifyOptions().TimestampTolerance90
	}
	var firstErr error
	for i, mark := range marks {
		mapping := ChapterMapping{
			Index: i, MarkType: mark.Type, PlayItemRef: mark.PlayItemRef,
			TargetTime: mark.Time, PID: pid,
		}
		if mark.EntryESPID != 0 && mark.EntryESPID != pid {
			mapping.Issues = append(mapping.Issues, Issue{
				Severity: SeverityWarning, Code: "chapter_mark_pid_mismatch",
				PID: uint16Ptr(mark.EntryESPID),
				Message: fmt.Sprintf("chapter %d entry_ES_PID is %d, selected video PID is %d",
					i, mark.EntryESPID, pid),
			})
		}
		epEntry, lookupErr := ep.LookupSPN(mark.Time, true)
		if lookupErr != nil {
			if firstErr == nil {
				firstErr = lookupErr
			}
			issue := Issue{
				Severity: SeverityError, Code: "chapter_not_indexed", PID: uint16Ptr(pid),
				Message: fmt.Sprintf("chapter %d at %s: %v", i, mark.Time, lookupErr),
			}
			mapping.Issues = append(mapping.Issues, issue)
			report.add(issue)
			continue
		}
		mapping.EPMappedSPN = epEntry.SPN
		mapping.EPMappedTime = epEntry.PTS

		epAU, epAUPresent := clip.AccessUnitAtSPN(pid, epEntry.SPN)
		epAUMatches := false
		if epAUPresent {
			mapping.EPMappedTime = epAU.PTS90.MediaTime()
			epAUMatches = epAU.HasPTS &&
				abs64(int64(epAU.PTS90)-int64(epEntry.PTS)*2) <= opts.TimestampTolerance90
		}
		var chosen AccessUnit
		chosenPresent := false
		if epAUMatches {
			chosen, chosenPresent = epAU, true
		} else {
			chosen, chosenPresent = clip.LastAtOrBeforePTS(pid, mark.Time)
			mapping.Corrected = true
			detail := "EP-map entry is not a matching PES access unit"
			if !epAUPresent {
				detail = fmt.Sprintf("no PES access unit starts at EP SPN %d", epEntry.SPN)
			} else if epAU.HasPTS {
				detail = fmt.Sprintf("EP-map PTS %s does not match PES PTS at SPN %d (%s)",
					epEntry.PTS, epEntry.SPN, epAU.PTS90.MediaTime())
			}
			mapping.Issues = append(mapping.Issues, Issue{
				Severity: SeverityError, Code: "chapter_index_corrected",
				PID: uint16Ptr(pid), SPN: uint32Ptr(epEntry.SPN),
				Message: detail,
			})
		}
		if !chosenPresent {
			if firstErr == nil {
				firstErr = ErrTimestampNotFound
			}
			issue := Issue{
				Severity: SeverityError, Code: "chapter_not_found", PID: uint16Ptr(pid),
				Message: fmt.Sprintf("no actual access unit at or before chapter %d (%s)", i, mark.Time),
			}
			mapping.Issues = append(mapping.Issues, issue)
			report.add(issue)
			continue
		}
		mapping.SPN = chosen.SPN
		mapping.PacketOffset = int64(chosen.SPN) * int64(clip.PacketSize)
		mapping.MediaTime = chosen.PTS90.MediaTime()
		mapping.PTS90 = chosen.PTS90
		if mapping.EPMappedSPN == chosen.SPN && !mapping.Corrected {
			mapping.EPMappedTime = mapping.MediaTime
		}
		// A corrected mapping is useful diagnostic output, but it means the
		// CLPI index itself is inconsistent with the clip.
		for _, issue := range mapping.Issues {
			report.add(issue)
		}
		report.Mappings = append(report.Mappings, mapping)
	}
	return report, firstErr
}

// ResolvePlaylistChapters validates mark playitem references and resolves
// chapter marks against one clip. clipID may be empty to skip the identifier
// check.
func ResolvePlaylistChapters(pl *Playlist, clpi *CLPI, clip *ClipIndex, clipID string, opts ChapterOptions) (*ChapterReport, error) {
	marks := pl.Chapters()
	filtered := make([]ClipMark, 0, len(marks))
	for _, mark := range marks {
		pi, err := pl.PlayItem(mark.PlayItemRef)
		if err != nil {
			return nil, err
		}
		if clipID != "" && pi.ClipID != clipID {
			continue
		}
		filtered = append(filtered, mark)
	}
	report, err := ResolveChapters(clpi, clip, filtered, opts)
	if report == nil {
		return report, err
	}
	for i := range report.Mappings {
		mapping := &report.Mappings[i]
		if mapping.Index < 0 || mapping.Index >= len(filtered) {
			continue
		}
		mark := filtered[mapping.Index]
		pi, piErr := pl.PlayItem(mark.PlayItemRef)
		if piErr != nil {
			mapping.Issues = append(mapping.Issues, Issue{
				Severity: SeverityError, Code: "chapter_playitem_missing",
				Message: piErr.Error(),
			})
			continue
		}
		mapping.ClipID = pi.ClipID
		if mark.Time < pi.InTime || mark.Time > pi.OutTime {
			issue := Issue{
				Severity: SeverityError, Code: "chapter_outside_playitem",
				Message: fmt.Sprintf("mark time %s is outside playitem %d range %s..%s",
					mark.Time, pi.Index, pi.InTime, pi.OutTime),
			}
			mapping.Issues = append(mapping.Issues, issue)
			report.add(issue)
		}
	}
	if err != nil {
		return report, err
	}
	return report, nil
}

// ValidateEPMapAndResolve is a convenience wrapper: it validates all EP-map
// streams, then only resolves chapters when the index is present.
func ValidateEPMapAndResolve(clpi *CLPI, clip *ClipIndex, marks []ClipMark, opts ChapterOptions) (*ValidationReport, *ChapterReport, error) {
	validation := Verify(clpi, clip, DefaultVerifyOptions())
	chapters, err := ResolveChapters(clpi, clip, marks, opts)
	return validation, chapters, err
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
