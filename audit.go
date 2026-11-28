package byterange

import (
	"bytes"
	"fmt"
	"io"
	"sort"
)

// Media is one resource addressed by a playlist URI.
type Media struct {
	Reader io.ReaderAt
	Size   uint64
}

// BytesMedia creates an in-memory media resource.
func BytesMedia(data []byte) Media {
	return Media{Reader: bytes.NewReader(data), Size: uint64(len(data))}
}

// MediaResolver returns the media resource for a playlist URI.
type MediaResolver func(uri string) (Media, error)

// RangeAudit records one manifest range and its exact box intersections.
type RangeAudit struct {
	Index          int        `json:"index"`
	Kind           RangeKind  `json:"kind"`
	URI            string     `json:"uri"`
	Range          ByteRange  `json:"range"`
	ExplicitOffset bool       `json:"explicit_offset"`
	End            uint64     `json:"end"`
	Boxes          []BoxMatch `json:"boxes"`
	Moofs          []Box      `json:"moofs"`
	Mdats          []Box      `json:"mdats"`
	Fragment       int        `json:"fragment"`
}

// ResourceAudit contains media structure and all ranges sharing one URI.
type ResourceAudit struct {
	URI       string       `json:"uri"`
	Size      uint64       `json:"size"`
	Boxes     []Box        `json:"boxes"`
	Fragments []Fragment   `json:"fragments"`
	Ranges    []RangeAudit `json:"ranges"`
	Issues    []Issue      `json:"issues"`
}

// AuditReport is the result of checking a playlist against its media.
type AuditReport struct {
	Resources []ResourceAudit `json:"resources"`
	Issues    []Issue         `json:"issues"`
	Warnings  []string        `json:"warnings,omitempty"`
}

// AuditPlaylist validates every declared byte range and maps it to top-level
// ISO BMFF boxes. Ranges are grouped by URI; each resource is read at most once.
func AuditPlaylist(p *Playlist, resolve MediaResolver) (*AuditReport, error) {
	if p == nil {
		return nil, fmt.Errorf("nil playlist")
	}
	if resolve == nil {
		return nil, fmt.Errorf("nil media resolver")
	}
	report := &AuditReport{Resources: make([]ResourceAudit, 0)}
	groups := groupRanges(p.Ranges)
	for _, uri := range orderedURIs(p.Ranges) {
		entries := groups[uri]
		media, err := resolve(uri)
		if err != nil {
			return nil, fmt.Errorf("resolve %q: %w", uri, err)
		}
		boxes, err := ParseBoxes(media.Reader, media.Size)
		if err != nil {
			return nil, fmt.Errorf("parse media %q: %w", uri, err)
		}
		ra := ResourceAudit{
			URI: uri, Size: media.Size, Boxes: boxes,
			Fragments: BuildFragments(boxes), Ranges: make([]RangeAudit, 0, len(entries)),
		}
		intervals := make([]ByteRange, 0, len(entries))
		for _, entry := range entries {
			end, err := entry.rangeValue.End()
			if err != nil {
				return nil, fmt.Errorf("range %d: %w", entry.index, err)
			}
			matches, err := BoxesInRange(entry.rangeValue, boxes)
			if err != nil {
				return nil, fmt.Errorf("range %d: %w", entry.index, err)
			}
			audit := RangeAudit{
				Index: entry.index, Kind: entry.kind, URI: uri, Range: entry.rangeValue,
				ExplicitOffset: entry.explicit, End: end, Boxes: matches,
				Moofs: make([]Box, 0), Mdats: make([]Box, 0),
				Fragment: fragmentForRange(entry.rangeValue, ra.Fragments),
			}
			for _, match := range matches {
				switch match.Type {
				case "moof":
					audit.Moofs = append(audit.Moofs, match.Box)
				case "mdat":
					audit.Mdats = append(audit.Mdats, match.Box)
				}
			}
			if entry.kind != MapRange && len(audit.Moofs) == 0 && len(audit.Mdats) == 0 {
				report.Warnings = append(report.Warnings,
					fmt.Sprintf("range %d (%s) does not intersect a top-level moof or mdat", entry.index, uri))
			}
			ra.Ranges = append(ra.Ranges, audit)
			intervals = append(intervals, entry.rangeValue)
		}
		issues := CheckRanges(media.Size, intervals)
		for i := range issues {
			issues[i].Resource = uri
			issues[i].Range = entries[issues[i].Range].index
			if issues[i].Other >= 0 {
				issues[i].Other = entries[issues[i].Other].index
			}
		}
		ra.Issues = issues
		report.Issues = append(report.Issues, issues...)
		report.Resources = append(report.Resources, ra)
	}
	return report, nil
}

type indexedRange struct {
	index      int
	kind       RangeKind
	rangeValue ByteRange
	explicit   bool
}

func groupRanges(ranges []RangeEntry) map[string][]indexedRange {
	groups := make(map[string][]indexedRange)
	for i, r := range ranges {
		groups[r.URI] = append(groups[r.URI], indexedRange{
			index: i, kind: r.Kind, rangeValue: r.Range, explicit: r.ExplicitOffset,
		})
	}
	return groups
}

func orderedURIs(ranges []RangeEntry) []string {
	seen := make(map[string]bool)
	uris := make([]string, 0)
	for _, r := range ranges {
		if !seen[r.URI] {
			seen[r.URI] = true
			uris = append(uris, r.URI)
		}
	}
	return uris
}

func fragmentForRange(r ByteRange, fragments []Fragment) int {
	end, err := r.End()
	if err != nil {
		return -1
	}
	best, bestOverlap := -1, uint64(0)
	first := sort.Search(len(fragments), func(i int) bool {
		return fragments[i].End > r.Offset
	})
	for i, frag := range fragments[first:] {
		if frag.Start >= end {
			break
		}
		overlapStart := max(frag.Start, r.Offset)
		overlapEnd := min(frag.End, end)
		if overlapEnd > overlapStart {
			overlap := overlapEnd - overlapStart
			if overlap > bestOverlap {
				best, bestOverlap = first+i, overlap
			}
		}
	}
	return best
}

// IssuesByKind is a small reporting helper for deterministic summaries.
func (r *AuditReport) IssuesByKind() map[IssueKind]int {
	counts := make(map[IssueKind]int)
	for _, issue := range r.Issues {
		counts[issue.Kind]++
	}
	return counts
}

// SortIssues orders issues by resource and byte position. AuditPlaylist already
// returns deterministic order; this helper is useful after merging reports.
func (r *AuditReport) SortIssues() {
	sort.SliceStable(r.Issues, func(i, j int) bool {
		if r.Issues[i].Resource != r.Issues[j].Resource {
			return r.Issues[i].Resource < r.Issues[j].Resource
		}
		if r.Issues[i].Start != r.Issues[j].Start {
			return r.Issues[i].Start < r.Issues[j].Start
		}
		return r.Issues[i].Kind < r.Issues[j].Kind
	})
}
