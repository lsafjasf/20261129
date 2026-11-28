package byterange

import (
	"fmt"
	"sort"
)

// Fix records one manifest-only range replacement.
type Fix struct {
	Index    int       `json:"index"`
	Kind     RangeKind `json:"kind"`
	URI      string    `json:"uri"`
	Old      ByteRange `json:"old"`
	New      ByteRange `json:"new"`
	Fragment int       `json:"fragment"`
}

// RepairResult reports edits and any ranges that cannot be reconstructed
// without guessing. RemainingIssues are checked again after the edits.
type RepairResult struct {
	Changed         bool     `json:"changed"`
	Fixes           []Fix    `json:"fixes"`
	Unresolved      []string `json:"unresolved,omitempty"`
	RemainingIssues []Issue  `json:"remaining_issues,omitempty"`
}

// RepairPlaylist reconstructs media ranges from top-level fragments and applies
// them to the playlist. The media ReaderAt is only read; only p.Lines changes.
//
// A resource is repaired when the number of segment/part ranges equals the
// number of moof/mdat fragments. This one-to-one constraint prevents guessing
// when a playlist intentionally references only a subset of a file.
func RepairPlaylist(p *Playlist, resolve MediaResolver) (*RepairResult, error) {
	if p == nil {
		return nil, fmt.Errorf("nil playlist")
	}
	if resolve == nil {
		return nil, fmt.Errorf("nil media resolver")
	}
	result := &RepairResult{Fixes: make([]Fix, 0)}
	groups := groupRanges(p.Ranges)
	type mediaInfo struct {
		size      uint64
		fragments []Fragment
	}
	infos := make(map[string]mediaInfo)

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
		fragments := BuildFragments(boxes)
		infos[uri] = mediaInfo{size: media.Size, fragments: fragments}

		mediaEntries := make([]indexedRange, 0)
		mapEntries := make([]indexedRange, 0)
		for _, entry := range entries {
			if entry.kind == MapRange {
				mapEntries = append(mapEntries, entry)
			} else {
				mediaEntries = append(mediaEntries, entry)
			}
		}
		if len(mapEntries) == 1 {
			target, ok := initializationRange(media.Size, boxes, fragments)
			if ok {
				if err := applyFix(p, mapEntries[0], target, -1, result); err != nil {
					return nil, err
				}
			} else {
				result.Unresolved = append(result.Unresolved,
					fmt.Sprintf("map range %d (%s): no initialization span can be derived", mapEntries[0].index, uri))
			}
		} else if len(mapEntries) > 1 {
			for _, entry := range mapEntries {
				result.Unresolved = append(result.Unresolved,
					fmt.Sprintf("map range %d (%s): multiple map ranges are ambiguous", entry.index, uri))
			}
		}

		if len(mediaEntries) == 0 || len(fragments) == 0 {
			if len(mediaEntries) > 0 {
				for _, entry := range mediaEntries {
					result.Unresolved = append(result.Unresolved,
						fmt.Sprintf("range %d (%s): no moof/mdat fragment available", entry.index, uri))
				}
			}
			continue
		}
		if len(mediaEntries) != len(fragments) {
			for _, entry := range mediaEntries {
				result.Unresolved = append(result.Unresolved,
					fmt.Sprintf("range %d (%s): %d ranges do not match %d fragments",
						entry.index, uri, len(mediaEntries), len(fragments)))
			}
			continue
		}
		for i, entry := range mediaEntries {
			frag := fragments[i]
			if frag.End <= frag.Start {
				result.Unresolved = append(result.Unresolved,
					fmt.Sprintf("range %d (%s): fragment %d has no bytes", entry.index, uri, i))
				continue
			}
			if len(frag.Mdats) == 0 {
				result.Unresolved = append(result.Unresolved,
					fmt.Sprintf("range %d (%s): fragment %d has no mdat", entry.index, uri, i))
				continue
			}
			target := ByteRange{Offset: frag.Start, Length: frag.End - frag.Start}
			if err := applyFix(p, entry, target, i, result); err != nil {
				return nil, err
			}
		}
	}

	// Re-check the now-current ranges by URI.
	current := groupRanges(p.Ranges)
	for _, uri := range orderedURIs(p.Ranges) {
		info, ok := infos[uri]
		if !ok {
			continue
		}
		intervals := make([]ByteRange, 0, len(current[uri]))
		for _, entry := range current[uri] {
			intervals = append(intervals, entry.rangeValue)
		}
		issues := CheckRanges(info.size, intervals)
		for i := range issues {
			issues[i].Resource = uri
			issues[i].Range = current[uri][issues[i].Range].index
			if issues[i].Other >= 0 {
				issues[i].Other = current[uri][issues[i].Other].index
			}
		}
		result.RemainingIssues = append(result.RemainingIssues, issues...)
	}
	sort.SliceStable(result.Fixes, func(i, j int) bool {
		return result.Fixes[i].Index < result.Fixes[j].Index
	})
	return result, nil
}

func initializationRange(size uint64, boxes []Box, fragments []Fragment) (ByteRange, bool) {
	if len(fragments) > 0 {
		end := fragments[0].Start
		if end == 0 {
			return ByteRange{}, false
		}
		return ByteRange{Offset: 0, Length: end}, true
	}
	if size == 0 || len(boxes) == 0 {
		return ByteRange{}, false
	}
	return ByteRange{Offset: 0, Length: size}, true
}

func applyFix(p *Playlist, entry indexedRange, target ByteRange, fragment int, result *RepairResult) error {
	if entry.index < 0 || entry.index >= len(p.Ranges) {
		return fmt.Errorf("range index %d out of bounds", entry.index)
	}
	old := p.Ranges[entry.index].Range
	changed, err := p.SetRange(entry.index, target)
	if err != nil {
		return fmt.Errorf("repair range %d: %w", entry.index, err)
	}
	if changed {
		result.Changed = true
		result.Fixes = append(result.Fixes, Fix{
			Index: entry.index, Kind: entry.kind, URI: p.Ranges[entry.index].URI,
			Old: old, New: target, Fragment: fragment,
		})
	}
	return nil
}
