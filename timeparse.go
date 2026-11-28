package bdav

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseMediaTime parses either an integer count of 45 kHz ticks or a clock
// value (HH:MM:SS.mmm, MM:SS.mmm, SS.mmm). Unit-suffixed durations such as
// "1h2m3.5s" are also accepted.
func ParseMediaTime(s string) (MediaTime, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty media time")
	}
	if isDigits(s) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, err
		}
		return MediaTime(n), nil
	}
	if strings.Contains(s, ":") {
		return parseClock(s)
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid media time %q", s)
	}
	return MediaTime(d.Nanoseconds() * TickRate / int64(time.Second)), nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func parseClock(s string) (MediaTime, error) {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("invalid clock %q", s)
	}
	hours := int64(0)
	start := 0
	if len(parts) == 3 {
		var err error
		hours, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil || hours < 0 {
			return 0, fmt.Errorf("invalid clock hours in %q", s)
		}
		start = 1
	}
	minutes, err := strconv.ParseInt(parts[start], 10, 64)
	if err != nil || minutes < 0 || minutes > 59 {
		return 0, fmt.Errorf("invalid clock minutes in %q", s)
	}
	secPart := parts[start+1]
	secStrings := strings.SplitN(secPart, ".", 2)
	seconds, err := strconv.ParseInt(secStrings[0], 10, 64)
	if err != nil || seconds < 0 || seconds > 59 {
		return 0, fmt.Errorf("invalid clock seconds in %q", s)
	}
	nanos := int64(0)
	if len(secStrings) == 2 {
		frac := secStrings[1]
		if frac == "" || len(frac) > 9 || !isDigits(frac) {
			return 0, fmt.Errorf("invalid clock fraction in %q", s)
		}
		frac += strings.Repeat("0", 9-len(frac))
		nanos, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid clock fraction in %q", s)
		}
	}
	total := time.Duration(hours)*time.Hour +
		time.Duration(minutes)*time.Minute +
		time.Duration(seconds)*time.Second +
		time.Duration(nanos)
	return MediaTime(total.Nanoseconds() * TickRate / int64(time.Second)), nil
}
