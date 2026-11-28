package dvbepg

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidBCD  = errors.New("invalid DVB BCD value")
	ErrInvalidTime = errors.New("invalid DVB time")
	ErrInvalidDate = errors.New("invalid DVB date")
)

// mjdEpoch is the epoch defined for the Modified Julian Date used by DVB.
var mjdEpoch = time.Date(1858, time.November, 17, 0, 0, 0, 0, time.UTC)

// ParseDVBStartTime parses the five-byte EIT start_time field: a two-byte MJD
// followed by three BCD bytes (HH MM SS). DVB EIT times are UTC.
func ParseDVBStartTime(raw []byte) (time.Time, error) {
	if len(raw) != 5 {
		return time.Time{}, fmt.Errorf("%w: start_time must be 5 bytes, got %d", ErrInvalidTime, len(raw))
	}
	mjd := uint16(raw[0])<<8 | uint16(raw[1])
	return TimeFromMJD(mjd, [3]byte{raw[2], raw[3], raw[4]})
}

// TimeFromMJD converts an EIT MJD date and BCD clock to an absolute UTC time.
func TimeFromMJD(mjd uint16, clock [3]byte) (time.Time, error) {
	date, err := DecodeMJD(mjd)
	if err != nil {
		return time.Time{}, err
	}
	hour, err := decodeBCDByte(clock[0])
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: hour: %w", ErrInvalidTime, err)
	}
	minute, err := decodeBCDByte(clock[1])
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: minute: %w", ErrInvalidTime, err)
	}
	second, err := decodeBCDByte(clock[2])
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: second: %w", ErrInvalidTime, err)
	}
	if minute > 59 || second > 59 {
		return time.Time{}, fmt.Errorf("%w: %02d:%02d:%02d", ErrInvalidTime, hour, minute, second)
	}

	// A few broadcasters use 24:00:00 for the following midnight. Accepting it
	// avoids wrapping an event back to the start of its original day.
	if hour == 24 && minute == 0 && second == 0 {
		return date.Add(24 * time.Hour), nil
	}
	if hour > 23 {
		return time.Time{}, fmt.Errorf("%w: hour %d", ErrInvalidTime, hour)
	}
	return date.Add(time.Duration(hour)*time.Hour +
		time.Duration(minute)*time.Minute +
		time.Duration(second)*time.Second), nil
}

// DecodeMJD converts a Modified Julian Date to midnight UTC.
func DecodeMJD(mjd uint16) (time.Time, error) {
	if mjd == 0xffff {
		return time.Time{}, fmt.Errorf("%w: undefined date", ErrInvalidDate)
	}
	return mjdEpoch.AddDate(0, 0, int(mjd)), nil
}

// ParseDVBDuration parses the three-byte BCD EIT duration field (HH MM SS).
// It returns a magnitude only; callers must add it to an absolute start time
// rather than to a clock time.
func ParseDVBDuration(raw []byte) (time.Duration, error) {
	if len(raw) != 3 {
		return 0, fmt.Errorf("%w: duration must be 3 bytes, got %d", ErrInvalidTime, len(raw))
	}
	return DurationFromBCD([3]byte{raw[0], raw[1], raw[2]})
}

// DurationFromBCD converts an EIT BCD duration to a time.Duration.
func DurationFromBCD(raw [3]byte) (time.Duration, error) {
	hour, err := decodeBCDByte(raw[0])
	if err != nil {
		return 0, fmt.Errorf("%w: duration hour: %w", ErrInvalidTime, err)
	}
	minute, err := decodeBCDByte(raw[1])
	if err != nil {
		return 0, fmt.Errorf("%w: duration minute: %w", ErrInvalidTime, err)
	}
	second, err := decodeBCDByte(raw[2])
	if err != nil {
		return 0, fmt.Errorf("%w: duration second: %w", ErrInvalidTime, err)
	}
	if minute > 59 || second > 59 {
		return 0, fmt.Errorf("%w: duration %02d:%02d:%02d", ErrInvalidTime, hour, minute, second)
	}
	return time.Duration(hour)*time.Hour +
		time.Duration(minute)*time.Minute +
		time.Duration(second)*time.Second, nil
}

// DecodeBCD decodes two packed decimal digits.
func DecodeBCD(value byte) (uint8, error) {
	decoded, err := decodeBCDByte(value)
	return uint8(decoded), err
}

func decodeBCDByte(value byte) (int, error) {
	high := int(value >> 4)
	low := int(value & 0x0f)
	if high > 9 || low > 9 {
		return 0, fmt.Errorf("%w: 0x%02x", ErrInvalidBCD, value)
	}
	return high*10 + low, nil
}

// ParseDVBEvent builds an event from the five-byte start time and three-byte
// duration fields found in an EIT event loop.
func ParseDVBEvent(service Service, eventID uint16, version uint8, startRaw, durationRaw []byte) (Event, error) {
	start, err := ParseDVBStartTime(startRaw)
	if err != nil {
		return Event{}, err
	}
	duration, err := ParseDVBDuration(durationRaw)
	if err != nil {
		return Event{}, err
	}
	return Event{
		Service:  service,
		EventID:  eventID,
		Version:  NormalizeVersion(version),
		Start:    start,
		Duration: duration,
	}, nil
}
