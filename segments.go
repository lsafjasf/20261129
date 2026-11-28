package quicmedia

import "sort"

type segment struct {
	start uint64
	data  []byte
}

func (s segment) end() uint64 {
	return s.start + uint64(len(s.data))
}

// addSegment returns a new, sorted segment list. It never mutates the existing
// byte slices, so an overlap rejection is atomic from the object's point of
// view.
func addSegment(existing []segment, start uint64, data []byte, policy OverlapPolicy) ([]segment, uint64, uint64, error) {
	if len(data) == 0 {
		return existing, 0, 0, nil
	}

	end := start + uint64(len(data))
	var overlapBytes, conflictBytes uint64
	for _, old := range existing {
		left, right := start, end
		if old.start > left {
			left = old.start
		}
		if old.end() < right {
			right = old.end()
		}
		if left >= right {
			continue
		}
		overlapBytes += right - left
		for pos := left; pos < right; pos++ {
			if data[pos-start] != old.data[pos-old.start] {
				conflictBytes++
			}
		}
	}
	if conflictBytes > 0 && policy == RejectConflicts {
		return existing, overlapBytes, conflictBytes,
			ErrOverlapConflict
	}

	var merged []segment
	switch policy {
	case NewestWins:
		merged = make([]segment, 0, len(existing)+2)
		for _, old := range existing {
			if old.end() <= start || old.start >= end {
				merged = append(merged, old)
				continue
			}
			if old.start < start {
				merged = append(merged, segment{
					start: old.start,
					data:  old.data[:start-old.start],
				})
			}
			if old.end() > end {
				merged = append(merged, segment{
					start: end,
					data:  old.data[end-old.start:],
				})
			}
		}
		merged = append(merged, segment{start: start, data: data})
	default:
		merged = fillUncovered(existing, start, data)
	}
	return coalesce(merged), overlapBytes, conflictBytes, nil
}

// fillUncovered preserves all existing bytes and adds only the parts of
// [start,start+len(data)) that no existing segment covers. It implements both
// RejectConflicts (after conflict validation) and OldestWins.
func fillUncovered(existing []segment, start uint64, data []byte) []segment {
	end := start + uint64(len(data))
	out := append([]segment(nil), existing...)
	cursor := start

	for _, old := range existing {
		if old.end() <= cursor {
			continue
		}
		if old.start >= end {
			break
		}
		if old.start > cursor {
			out = append(out, segment{
				start: cursor,
				data:  data[cursor-start : old.start-start],
			})
		}
		if old.end() > cursor {
			cursor = old.end()
		}
		if cursor >= end {
			break
		}
	}
	if cursor < end {
		out = append(out, segment{
			start: cursor,
			data:  data[cursor-start:],
		})
	}
	return out
}

func coalesce(in []segment) []segment {
	if len(in) < 2 {
		return in
	}
	sort.Slice(in, func(i, j int) bool { return in[i].start < in[j].start })
	out := make([]segment, 0, len(in))
	for _, seg := range in {
		if len(seg.data) == 0 {
			continue
		}
		if len(out) == 0 || out[len(out)-1].end() != seg.start {
			out = append(out, seg)
			continue
		}
		prev := &out[len(out)-1]
		prev.data = append(prev.data, seg.data...)
	}
	return out
}

func joinSegments(segments []segment) (uint64, uint64, []byte, []Range) {
	if len(segments) == 0 {
		return 0, 0, nil, nil
	}
	start := segments[0].start
	end := segments[len(segments)-1].end()
	total := 0
	for _, seg := range segments {
		total += len(seg.data)
	}
	data := make([]byte, 0, total)
	var missing []Range
	for i, seg := range segments {
		if i > 0 {
			prevEnd := segments[i-1].end()
			if prevEnd < seg.start {
				missing = append(missing, Range{Start: prevEnd, End: seg.start})
			}
		}
		data = append(data, seg.data...)
	}
	return start, end, data, missing
}
