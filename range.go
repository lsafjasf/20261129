// Package byterange parses and audits byte-range media manifests.
package byterange

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrInvalidRange  = errors.New("invalid byte range")
	ErrRangeOverflow = errors.New("byte range overflows uint64")
)

// ByteRange is a half-open byte interval [Offset, Offset+Length).
// Length is always positive. End is exclusive and is checked for overflow.
type ByteRange struct {
	Offset uint64 `json:"offset"`
	Length uint64 `json:"length"`
}

// Interval is an alias retained for callers that prefer interval terminology.
type Interval = ByteRange

// Range is a short alias for ByteRange.
type Range = ByteRange

func (r ByteRange) End() (uint64, error) {
	if r.Length == 0 {
		return 0, fmt.Errorf("%w: zero length", ErrInvalidRange)
	}
	if r.Offset > math.MaxUint64-r.Length {
		return 0, ErrRangeOverflow
	}
	return r.Offset + r.Length, nil
}

func (r ByteRange) String() string {
	return fmt.Sprintf("%d@%d", r.Length, r.Offset)
}

// ParseByteRange accepts the forms used by HLS, DASH and HTTP byte ranges:
//
//	<length>[@<offset>]      HLS EXT-X-BYTERANGE / BYTERANGE
//	bytes=<first>-<last>     inclusive HTTP / DASH range
//	<first>-<last>           inclusive shorthand
//
// Each numeric field is parsed independently as decimal or prefixed
// hexadecimal (0x). A bare number is decimal, so "10" is never silently
// interpreted as hexadecimal.
func ParseByteRange(s string) (ByteRange, error) {
	return ParseInterval(s)
}

// ParseRange is an alias for ParseByteRange.
func ParseRange(s string) (ByteRange, error) {
	return ParseByteRange(s)
}

func ParseInterval(s string) (ByteRange, error) {
	v := strings.TrimSpace(s)
	v = strings.Trim(v, "\"")
	if v == "" {
		return ByteRange{}, fmt.Errorf("%w: empty", ErrInvalidRange)
	}
	upper := strings.ToUpper(v)
	switch {
	case strings.HasPrefix(upper, "BYTERANGE="):
		v = strings.TrimSpace(v[len("BYTERANGE="):])
		v = strings.Trim(v, "\"")
	case strings.HasPrefix(upper, "RANGE:"):
		v = strings.TrimSpace(v[len("RANGE:"):])
	}

	if len(v) >= 6 && strings.EqualFold(v[:6], "bytes=") {
		v = strings.TrimSpace(v[6:])
	} else if len(v) >= 6 && strings.EqualFold(v[:6], "bytes ") {
		v = strings.TrimSpace(v[6:])
	}
	if i := strings.IndexByte(v, '/'); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}

	if at := strings.IndexByte(v, '@'); at >= 0 {
		if strings.Count(v, "@") != 1 {
			return ByteRange{}, fmt.Errorf("%w: %q", ErrInvalidRange, s)
		}
		length, err := parseUint(v[:at])
		if err != nil {
			return ByteRange{}, fieldError("length", s, err)
		}
		offset, err := parseUint(v[at+1:])
		if err != nil {
			return ByteRange{}, fieldError("offset", s, err)
		}
		r := ByteRange{Offset: offset, Length: length}
		if _, err := r.End(); err != nil {
			return ByteRange{}, err
		}
		return r, nil
	}

	if dash := strings.IndexByte(v, '-'); dash >= 0 {
		if strings.Count(v, "-") != 1 {
			return ByteRange{}, fmt.Errorf("%w: %q", ErrInvalidRange, s)
		}
		first, err := parseUint(v[:dash])
		if err != nil {
			return ByteRange{}, fieldError("first byte", s, err)
		}
		last, err := parseUint(v[dash+1:])
		if err != nil {
			return ByteRange{}, fieldError("last byte", s, err)
		}
		if last < first {
			return ByteRange{}, fmt.Errorf("%w: last byte precedes first byte", ErrInvalidRange)
		}
		r := ByteRange{Offset: first, Length: last - first + 1}
		if _, err := r.End(); err != nil {
			return ByteRange{}, err
		}
		return r, nil
	}

	length, err := parseUint(v)
	if err != nil {
		return ByteRange{}, fieldError("length", s, err)
	}
	r := ByteRange{Length: length}
	if _, err := r.End(); err != nil {
		return ByteRange{}, err
	}
	return r, nil
}

func parseUint(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("empty number")
	}
	base := 10
	digits := s
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		base = 16
		digits = s[2:]
	}
	if digits == "" {
		return 0, errors.New("missing digits")
	}
	for _, c := range digits {
		valid := c >= '0' && c <= '9'
		if base == 16 {
			valid = valid || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
		}
		if !valid {
			return 0, fmt.Errorf("not base-%d", base)
		}
	}
	n, err := strconv.ParseUint(digits, base, 64)
	if err != nil {
		return 0, err
	}
	return n, nil
}

func fieldError(field, input string, err error) error {
	return fmt.Errorf("%w: %s in %q: %v", ErrInvalidRange, field, input, err)
}

// IssueKind identifies a manifest interval defect.
type IssueKind string

const (
	IssueOverlap     IssueKind = "overlap"
	IssueGap         IssueKind = "gap"
	IssueOutOfBounds IssueKind = "out-of-bounds"
)

// Issue reports a defect in a group of byte ranges. Range and Other are
// zero-based indexes in the slice passed to CheckRanges; they are -1 when the
// issue does not involve two declared intervals.
type Issue struct {
	Kind     IssueKind `json:"kind"`
	Resource string    `json:"resource,omitempty"`
	Range    int       `json:"range"`
	Other    int       `json:"other"`
	Start    uint64    `json:"start"`
	End      uint64    `json:"end"`
	Message  string    `json:"message"`
}

// CheckRanges validates intervals against size (the resource length). It
// reports overflow and out-of-bounds ranges, then finds overlaps and holes in
// the union of ranges sorted by absolute offset.
func CheckRanges(size uint64, ranges []ByteRange) []Issue {
	issues := make([]Issue, 0)
	type item struct {
		index int
		start uint64
		end   uint64
	}
	items := make([]item, 0, len(ranges))
	for i, r := range ranges {
		end, err := r.End()
		if err != nil {
			issues = append(issues, Issue{
				Kind: IssueOutOfBounds, Range: i, Other: -1,
				Start: r.Offset, End: math.MaxUint64,
				Message: fmt.Sprintf("range %d cannot be represented: %v", i, err),
			})
			continue
		}
		if r.Offset >= size || end > size {
			issues = append(issues, Issue{
				Kind: IssueOutOfBounds, Range: i, Other: -1,
				Start: r.Offset, End: end,
				Message: fmt.Sprintf("range %d [%d,%d) exceeds resource size %d", i, r.Offset, end, size),
			})
		}
		items = append(items, item{index: i, start: r.Offset, end: end})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].start != items[j].start {
			return items[i].start < items[j].start
		}
		if items[i].end != items[j].end {
			return items[i].end > items[j].end
		}
		return items[i].index < items[j].index
	})

	if len(items) == 0 {
		return issues
	}
	coveredEnd := items[0].end
	coveredIndex := items[0].index
	for _, cur := range items[1:] {
		switch {
		case cur.start < coveredEnd:
			overlapEnd := min(cur.end, coveredEnd)
			issues = append(issues, Issue{
				Kind: IssueOverlap, Range: cur.index, Other: coveredIndex,
				Start: cur.start, End: overlapEnd,
				Message: fmt.Sprintf("range %d overlaps range %d in [%d,%d)", cur.index, coveredIndex, cur.start, overlapEnd),
			})
			if cur.end > coveredEnd {
				coveredEnd, coveredIndex = cur.end, cur.index
			}
		case cur.start > coveredEnd:
			issues = append(issues, Issue{
				Kind: IssueGap, Range: cur.index, Other: coveredIndex,
				Start: coveredEnd, End: cur.start,
				Message: fmt.Sprintf("gap [%d,%d) between ranges %d and %d", coveredEnd, cur.start, coveredIndex, cur.index),
			})
			coveredEnd, coveredIndex = cur.end, cur.index
		default:
			if cur.end > coveredEnd {
				coveredEnd, coveredIndex = cur.end, cur.index
			}
		}
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Start != issues[j].Start {
			return issues[i].Start < issues[j].Start
		}
		if issues[i].Kind != issues[j].Kind {
			return issues[i].Kind < issues[j].Kind
		}
		return issues[i].Range < issues[j].Range
	})
	return issues
}
