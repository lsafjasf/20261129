package hls

import (
	"strconv"
	"strings"

	"scte35planner/scte35"
)

// ParseCueTag parses one HLS line. It returns false for non-cue lines.
func ParseCueTag(line string) (CueTag, bool) {
	trimmed := strings.TrimSpace(line)
	upper := strings.ToUpper(trimmed)
	cue := CueTag{Type: CueUnknown}

	switch {
	case strings.HasPrefix(upper, "#EXT-X-CUE-OUT-CONT:"):
		cue.Type = CueOutCont
		value := trimmed[len("#EXT-X-CUE-OUT-CONT:"):]
		elapsed, duration, hasDuration := parseContinuation(value)
		cue.Elapsed = elapsed
		cue.Duration = duration
		cue.HasDuration = hasDuration
		return cue, true
	case strings.HasPrefix(upper, "#EXT-X-CUE-OUT:"):
		cue.Type = CueOut
		value := trimmed[len("#EXT-X-CUE-OUT:"):]
		populateCueOut(&cue, value)
		return cue, true
	case upper == "#EXT-X-CUE-OUT":
		cue.Type = CueOut
		return cue, true
	case strings.HasPrefix(upper, "#EXT-X-CUE-IN:"):
		cue.Type = CueIn
		value := trimmed[len("#EXT-X-CUE-IN:"):]
		populateRawSCTE35(&cue, value)
		return cue, true
	case upper == "#EXT-X-CUE-IN":
		cue.Type = CueIn
		return cue, true
	case strings.HasPrefix(upper, SCTE35TagName+":"):
		cue.Type = CueSCTE35
		value := trimmed[len(SCTE35TagName)+1:]
		populateRawSCTE35(&cue, value)
		return cue, true
	case strings.HasPrefix(upper, "#EXT-OATCLS-SCTE35:"):
		cue.Type = CueSCTE35
		value := trimmed[len("#EXT-OATCLS-SCTE35:"):]
		populateRawSCTE35(&cue, value)
		return cue, true
	case strings.HasPrefix(upper, "#EXT-X-SPLICEPOINT-SCTE35:"):
		cue.Type = CueSCTE35
		value := trimmed[len("#EXT-X-SPLICEPOINT-SCTE35:"):]
		populateRawSCTE35(&cue, value)
		return cue, true
	default:
		return CueTag{}, false
	}
}

func populateCueOut(cue *CueTag, value string) {
	attrs := parseAttributes(value)
	if durationValue, ok := attrs["DURATION"]; ok {
		if duration, err := strconv.ParseFloat(durationValue, 64); err == nil && duration >= 0 {
			cue.Duration = duration
			cue.HasDuration = true
		}
	}
	if !cue.HasDuration {
		if duration, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && duration >= 0 {
			cue.Duration = duration
			cue.HasDuration = true
		}
	}
	for _, key := range []string{"SCTE35", "SCTE-35", "CUE"} {
		if raw, ok := attrs[key]; ok {
			populateRawSCTE35(cue, raw)
			return
		}
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(value)), "CUE=") {
		populateRawSCTE35(cue, value)
	}
}

func populateRawSCTE35(cue *CueTag, value string) {
	value = strings.TrimSpace(value)
	if attrs := parseAttributes(value); len(attrs) > 0 {
		for _, key := range []string{"CUE", "SCTE35", "SCTE-35"} {
			if raw, ok := attrs[key]; ok {
				value = raw
				break
			}
		}
		if raw, ok := attrs["DURATION"]; ok && !cue.HasDuration {
			if duration, err := strconv.ParseFloat(raw, 64); err == nil && duration >= 0 {
				cue.Duration = duration
				cue.HasDuration = true
			}
		}
	}
	cue.RawSCTE35 = strings.Trim(value, "\"")
	parsed, err := scte35.DecodeCue(cue.RawSCTE35)
	if err != nil {
		cue.ParseError = err.Error()
		return
	}
	cue.SCTE35 = parsed
	if duration, ok := parsed.DurationSeconds(); ok {
		cue.Duration = duration
		cue.HasDuration = true
	}
}

func parseContinuation(value string) (elapsed, duration float64, hasDuration bool) {
	value = strings.TrimSpace(value)
	if slash := strings.IndexByte(value, '/'); slash >= 0 {
		elapsed, _ = strconv.ParseFloat(strings.TrimSpace(value[:slash]), 64)
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(value[slash+1:]), 64); err == nil {
			duration = parsed
			hasDuration = true
		}
		return elapsed, duration, hasDuration
	}
	attrs := parseAttributes(value)
	elapsed, _ = strconv.ParseFloat(attrs["ELAPSED"], 64)
	if raw, ok := attrs["DURATION"]; ok {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil {
			duration = parsed
			hasDuration = true
		}
	}
	return elapsed, duration, hasDuration
}

func parseAttributes(value string) map[string]string {
	attrs := make(map[string]string)
	for _, part := range splitAttributes(value) {
		key, val, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToUpper(strings.TrimSpace(key))
		val = strings.Trim(strings.TrimSpace(val), "\"")
		attrs[key] = val
	}
	return attrs
}

func splitAttributes(value string) []string {
	var parts []string
	var current strings.Builder
	inQuotes := false
	for _, r := range value {
		switch r {
		case '"':
			inQuotes = !inQuotes
			current.WriteRune(r)
		case ',':
			if inQuotes {
				current.WriteRune(r)
			} else {
				parts = append(parts, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}
