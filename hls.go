package byterange

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// RangeKind identifies where a byte range came from.
type RangeKind string

const (
	SegmentRange RangeKind = "segment"
	MapRange     RangeKind = "map"
	PartRange    RangeKind = "part"
)

// RangeEntry is one byte range declared by a playlist. Line and ValueStart /
// ValueEnd identify the exact token in Playlist.Lines that Render can replace.
// ValueEnd excludes the closing quote for attributes.
type RangeEntry struct {
	Kind           RangeKind `json:"kind"`
	URI            string    `json:"uri"`
	Range          ByteRange `json:"range"`
	ExplicitOffset bool      `json:"explicit_offset"`
	Line           int       `json:"line"`
	ValueStart     int       `json:"-"`
	ValueEnd       int       `json:"-"`
}

// Playlist is a line-preserving HLS playlist. Only byte-range values are
// edited by this package; all other playlist text and the media are untouched.
type Playlist struct {
	Lines  []string
	Ranges []RangeEntry
}

// ParsePlaylist parses HLS byte ranges. Both sides of "length@offset" may
// independently use decimal or 0x-prefixed hexadecimal notation.
func ParsePlaylist(data []byte) (*Playlist, error) {
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("HLS playlist contains NUL bytes")
	}
	lines := strings.Split(string(data), "\n")
	if !hasM3UHeader(lines) {
		return nil, fmt.Errorf("missing #EXTM3U header")
	}

	p := &Playlist{Lines: lines}
	type pendingRange struct {
		line       int
		valueStart int
		valueEnd   int
		value      string
	}
	var pending *pendingRange
	lastEnd := make(map[string]uint64)
	pendingErrLine := -1

	for i, original := range lines {
		line := strings.TrimSuffix(original, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "#") {
			if pending == nil {
				delete(lastEnd, strings.TrimSpace(trimmed))
				continue
			}
			uri := strings.TrimSpace(trimmed)
			r, err := ParseByteRange(pending.value)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", pending.line+1, err)
			}
			explicit := strings.Contains(pending.value, "@")
			if !explicit {
				prevEnd, ok := lastEnd[uri]
				if !ok {
					return nil, fmt.Errorf("line %d: implicit byte-range offset has no preceding range for resource", pending.line+1)
				}
				r.Offset = prevEnd
			}
			end, err := r.End()
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", pending.line+1, err)
			}
			p.Ranges = append(p.Ranges, RangeEntry{
				Kind: SegmentRange, URI: uri, Range: r, ExplicitOffset: explicit,
				Line: pending.line, ValueStart: pending.valueStart, ValueEnd: pending.valueEnd,
			})
			lastEnd[uri] = end
			pending, pendingErrLine = nil, -1
			continue
		}

		if strings.HasPrefix(trimmed, "#EXT-X-BYTERANGE:") {
			if pending != nil {
				return nil, fmt.Errorf("line %d: EXT-X-BYTERANGE is not followed by a URI", pendingErrLine+1)
			}
			value := strings.TrimSpace(trimmed[len("#EXT-X-BYTERANGE:"):])
			start := strings.Index(line, value)
			if value == "" || start < 0 {
				return nil, fmt.Errorf("line %d: empty EXT-X-BYTERANGE", i+1)
			}
			pending = &pendingRange{
				line: i, valueStart: start, valueEnd: start + len(value), value: value,
			}
			pendingErrLine = i
			continue
		}

		if strings.HasPrefix(trimmed, "#EXT-X-MAP:") || strings.HasPrefix(trimmed, "#EXT-X-PART:") {
			kind := MapRange
			tagLen := len("#EXT-X-MAP:")
			if strings.HasPrefix(trimmed, "#EXT-X-PART:") {
				kind, tagLen = PartRange, len("#EXT-X-PART:")
			}
			attrs, err := parseAttributeList(line, strings.Index(line, "#")+tagLen)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			uri := attrs["URI"].Value
			if uri == "" {
				return nil, fmt.Errorf("line %d: %s has no URI", i+1, strings.TrimSuffix(strings.SplitN(trimmed, ":", 2)[0], ":"))
			}
			br, ok := attrs["BYTERANGE"]
			if !ok {
				continue
			}
			r, err := ParseByteRange(br.Value)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			explicit := strings.Contains(br.Value, "@")
			if !explicit {
				prevEnd, ok := lastEnd[uri]
				if !ok {
					return nil, fmt.Errorf("line %d: implicit byte-range offset has no preceding range for resource", i+1)
				}
				r.Offset = prevEnd
			}
			end, err := r.End()
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			p.Ranges = append(p.Ranges, RangeEntry{
				Kind: kind, URI: uri, Range: r, ExplicitOffset: explicit,
				Line: i, ValueStart: br.ValueStart, ValueEnd: br.ValueEnd,
			})
			lastEnd[uri] = end
		}
	}
	if pending != nil {
		return nil, fmt.Errorf("line %d: EXT-X-BYTERANGE is not followed by a URI", pendingErrLine+1)
	}
	return p, nil
}

// ParseHLS is an alias for ParsePlaylist.
func ParseHLS(data []byte) (*Playlist, error) {
	return ParsePlaylist(data)
}

func hasM3UHeader(lines []string) bool {
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		line = strings.TrimPrefix(line, "\ufeff")
		if line == "" {
			continue
		}
		return line == "#EXTM3U"
	}
	return false
}

// Attribute is a parsed HLS attribute and the exact [ValueStart,ValueEnd)
// span of its unquoted value.
type Attribute struct {
	Value      string
	ValueStart int
	ValueEnd   int
}

func parseAttributeList(line string, start int) (map[string]Attribute, error) {
	attrs := make(map[string]Attribute)
	if start < 0 || start > len(line) {
		return nil, fmt.Errorf("invalid attribute list offset")
	}
	for i := start; i < len(line); {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == ',') {
			i++
		}
		if i >= len(line) || line[i] == '\r' {
			break
		}
		nameStart := i
		for i < len(line) && line[i] != '=' && line[i] != ',' {
			i++
		}
		name := strings.TrimSpace(line[nameStart:i])
		if i >= len(line) || line[i] != '=' {
			return nil, fmt.Errorf("malformed attribute %q", name)
		}
		i++
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		var value string
		var valueStart, valueEnd int
		if i < len(line) && line[i] == '"' {
			i++
			valueStart = i
			for i < len(line) && line[i] != '"' {
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
					continue
				}
				i++
			}
			if i >= len(line) || line[i] != '"' {
				return nil, fmt.Errorf("unterminated quoted value for %s", name)
			}
			valueEnd = i
			value = line[valueStart:valueEnd]
			i++
		} else {
			valueStart = i
			for i < len(line) && line[i] != ',' && line[i] != '\r' {
				i++
			}
			valueEnd = i
			value = strings.TrimSpace(line[valueStart:valueEnd])
			valueStart += len(line[valueStart:valueEnd]) - len(strings.TrimLeft(line[valueStart:valueEnd], " \t"))
			valueEnd = valueStart + len(value)
		}
		if name != "" {
			attrs[name] = Attribute{Value: value, ValueStart: valueStart, ValueEnd: valueEnd}
		}
		for i < len(line) && line[i] != ',' {
			i++
		}
	}
	return attrs, nil
}

// Render serializes the playlist after any range replacements.
func (p *Playlist) Render() []byte {
	return []byte(strings.Join(p.Lines, "\n"))
}

// SetRange replaces one range entry with canonical decimal length@offset
// notation. It returns whether the entry was changed.
func (p *Playlist) SetRange(index int, r ByteRange) (bool, error) {
	if index < 0 || index >= len(p.Ranges) {
		return false, fmt.Errorf("range index %d out of bounds", index)
	}
	if _, err := r.End(); err != nil {
		return false, err
	}
	entry := &p.Ranges[index]
	if entry.Range == r {
		return false, nil
	}
	if entry.Line < 0 || entry.Line >= len(p.Lines) {
		return false, fmt.Errorf("range line %d out of bounds", entry.Line)
	}
	if entry.ValueStart < 0 || entry.ValueEnd < entry.ValueStart || entry.ValueEnd > len(p.Lines[entry.Line]) {
		return false, fmt.Errorf("range token span is invalid")
	}
	value := strconv.FormatUint(r.Length, 10) + "@" + strconv.FormatUint(r.Offset, 10)
	line := p.Lines[entry.Line]
	p.Lines[entry.Line] = line[:entry.ValueStart] + value + line[entry.ValueEnd:]
	adjustment := len(value) - (entry.ValueEnd - entry.ValueStart)
	for j := range p.Ranges {
		if j == index || p.Ranges[j].Line != entry.Line || p.Ranges[j].ValueStart <= entry.ValueStart {
			continue
		}
		p.Ranges[j].ValueStart += adjustment
		p.Ranges[j].ValueEnd += adjustment
	}
	p.Ranges[index].Range = r
	p.Ranges[index].ValueEnd = entry.ValueStart + len(value)
	p.Ranges[index].ExplicitOffset = true
	return true, nil
}
