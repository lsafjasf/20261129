package bdav

import (
	"fmt"
	"sort"
)

// VerifyOptions controls EP-map validation.
type VerifyOptions struct {
	// TimestampTolerance90 is the allowed difference between an EP-map time
	// (45 kHz, doubled for comparison) and the PES PTS (90 kHz).
	TimestampTolerance90 int64
}

// DefaultVerifyOptions returns strict defaults. EP_map stores 45 kHz values,
// so a one-tick difference in the doubled value is tolerated.
func DefaultVerifyOptions() VerifyOptions {
	return VerifyOptions{TimestampTolerance90: 2}
}

// Verify compares every EP-map entry with PES starts found in the clip.
func Verify(clpi *CLPI, clip *ClipIndex, opts VerifyOptions) *ValidationReport {
	report := &ValidationReport{CLPI: clpi, Clip: clip, Valid: true}
	if tolerance := opts.TimestampTolerance90; tolerance < 0 {
		opts.TimestampTolerance90 = 0
	}
	if len(clpi.EPStreams) == 0 {
		report.add(Issue{
			Severity: SeverityError, Code: "ep_map_missing",
			Message: "CLPI contains no EP-map streams; source packet zero is not a valid substitute",
		})
		return report
	}
	if clpi.Clip.NumSourcePackets != 0 {
		if uint64(clpi.Clip.NumSourcePackets) != clip.CompletePackets {
			report.add(Issue{
				Severity: SeverityError, Code: "clip_packet_count_mismatch",
				Message: fmt.Sprintf("CLPI declares %d source packets, clip contains %d",
					clpi.Clip.NumSourcePackets, clip.CompletePackets),
			})
		}
	}
	for _, clipIssue := range clip.Issues {
		report.add(clipIssue)
	}
	for i := range clpi.EPStreams {
		sv := verifyEPStream(clip, &clpi.EPStreams[i], opts)
		report.Streams = append(report.Streams, sv)
		for _, issue := range sv.Issues {
			report.add(issue)
		}
	}
	return report
}

func verifyEPStream(clip *ClipIndex, ep *EPStream, opts VerifyOptions) EPValidation {
	v := EPValidation{PID: ep.PID, StreamType: ep.StreamType, Entries: len(ep.Entries)}
	if len(ep.Entries) == 0 {
		v.Issues = append(v.Issues, Issue{
			Severity: SeverityError, Code: "ep_map_missing", PID: uint16Ptr(ep.PID),
			Message: fmt.Sprintf("EP-map for PID %d has no entries", ep.PID),
		})
		return v
	}
	for ci, coarse := range ep.Coarse {
		if coarse.PTS&1 != 0 {
			v.Issues = append(v.Issues, Issue{
				Severity: SeverityWarning, Code: "ep_coarse_pts_reserved",
				PID: uint16Ptr(ep.PID), Entry: intPtr(ci),
				Message: "coarse PTS reserved low bit is set",
			})
		}
		if coarse.SPN&0x1ffff != 0 {
			v.Issues = append(v.Issues, Issue{
				Severity: SeverityWarning, Code: "ep_coarse_spn_low_bits",
				PID: uint16Ptr(ep.PID), Entry: intPtr(ci),
				Message: fmt.Sprintf("coarse SPN %d has non-zero low 17 bits", coarse.SPN),
			})
		}
	}
	var prevPTS MediaTime
	var prevSPN uint32
	for i := range ep.Entries {
		e := &ep.Entries[i]
		if i > 0 {
			if e.PTS < prevPTS {
				v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_pts_not_monotonic",
					fmt.Sprintf("PTS %s is before previous EP PTS %s", e.PTS, prevPTS)))
			}
			if e.SPN < prevSPN {
				v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_spn_not_monotonic",
					fmt.Sprintf("SPN %d is before previous EP SPN %d", e.SPN, prevSPN)))
			}
			if e.PTS == prevPTS && e.SPN == prevSPN {
				v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_duplicate",
					"duplicate EP-map access point"))
			}
		}
		prevPTS, prevSPN = e.PTS, e.SPN

		if uint64(e.SPN) >= clip.SourcePackets {
			v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_spn_out_of_range",
				fmt.Sprintf("SPN %d is outside clip (%d packets)", e.SPN, clip.SourcePackets)))
			continue
		}
		if endSPN := uint64(e.SPN) + uint64(e.IEndPositionOffset); endSPN >= clip.SourcePackets {
			v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_i_end_out_of_range",
				fmt.Sprintf("I-picture end offset points past clip (%d packets)", clip.SourcePackets)))
		}
		if msg, bad := clip.packetBad(e.SPN); bad {
			v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_spn_invalid_packet", msg))
			continue
		}
		au, found := clip.AccessUnitAtSPN(ep.PID, e.SPN)
		if !found {
			near, hasNear := clip.NearestPTS(ep.PID, e.PTS)
			detail := "no PES access unit starts at this source packet"
			if hasNear {
				detail += fmt.Sprintf("; nearest actual AU is SPN %d at %s", near.SPN, near.PTS90.MediaTime())
			}
			v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_spn_not_access_unit", detail))
			continue
		}
		if !au.HasPTS {
			v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_access_unit_missing_pts",
				"PES packet at EP SPN has no PTS"))
			continue
		}
		delta := int64(au.PTS90) - int64(e.PTS)*2
		if delta < 0 {
			delta = -delta
		}
		if delta > opts.TimestampTolerance90 {
			v.Issues = append(v.Issues, entryIssue(ep.PID, i, "ep_timestamp_mismatch",
				fmt.Sprintf("EP-map PTS %s (90 kHz %d) differs from actual PES PTS %s (90 kHz %d)",
					e.PTS, int64(e.PTS)*2, au.PTS90.MediaTime(), au.PTS90)))
			continue
		}
		v.ValidEntries++
	}
	return v
}

func entryIssue(pid uint16, entry int, code, message string) Issue {
	return Issue{
		Severity: SeverityError, Code: code, PID: uint16Ptr(pid),
		Entry: intPtr(entry), Message: message,
	}
}

// SortIssues provides stable output for CLI and JSON users.
func SortIssues(issues []Issue) {
	order := map[string]int{
		"ep_map_missing": 0, "chapter_ep_map_missing": 1,
		"ep_spn_out_of_range": 2, "ep_spn_invalid_packet": 3,
		"ep_spn_not_access_unit": 4, "ep_timestamp_mismatch": 5,
	}
	sort.SliceStable(issues, func(i, j int) bool {
		oi, okI := order[issues[i].Code]
		oj, okJ := order[issues[j].Code]
		if okI != okJ {
			return okI
		}
		if okI && oi != oj {
			return oi < oj
		}
		if issues[i].Entry != nil && issues[j].Entry != nil && *issues[i].Entry != *issues[j].Entry {
			return *issues[i].Entry < *issues[j].Entry
		}
		return issues[i].Message < issues[j].Message
	})
}
