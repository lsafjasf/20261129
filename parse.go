package emsg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
)

var (
	// ErrTruncated means a box header or payload ended before its declared size.
	ErrTruncated = errors.New("emsg: truncated box")

	// ErrInvalidBox means a box has an impossible size or header.
	ErrInvalidBox = errors.New("emsg: invalid box")

	// ErrUnsupportedVersion means the emsg version is neither 0 nor 1.
	ErrUnsupportedVersion = errors.New("emsg: unsupported event message version")

	// ErrMalformedString means scheme_id_uri or value is not NUL terminated.
	ErrMalformedString = errors.New("emsg: malformed event string")

	// ErrInexactBaseTime means the supplied segment start cannot be represented
	// exactly in the event timescale.
	ErrInexactBaseTime = errors.New("emsg: segment start is not exact in event timescale")
)

// ParseError adds the byte offset of the failing box or field.
type ParseError struct {
	Offset int64
	Err    error
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%v at offset %d", e.Err, e.Offset)
}

func (e *ParseError) Unwrap() error {
	return e.Err
}

// ParseOption configures parsing of version 0 event messages. Version 1
// messages already carry an absolute presentation time and do not need a
// segment start.
type ParseOption func(*parseConfig) error

type parseConfig struct {
	segmentStart    MediaTime
	hasSegmentStart bool
}

// WithSegmentStart supplies the earliest media presentation time of the
// segment. It is added to presentation_time_delta for version 0 events.
func WithSegmentStart(start MediaTime) ParseOption {
	return func(cfg *parseConfig) error {
		if !start.Valid() {
			return ErrInvalidTimescale
		}
		cfg.segmentStart = start
		cfg.hasSegmentStart = true
		return nil
	}
}

// WithSegmentStartTicks is a convenience form of WithSegmentStart.
func WithSegmentStartTicks(value uint64, timescale uint32) ParseOption {
	return WithSegmentStart(NewMediaTime(value, timescale))
}

// Parse scans a media segment for emsg boxes. It descends into MP4 container
// boxes such as moof and traf, but never scans mdat payload bytes. Version 0
// events use the segment start supplied by WithSegmentStart; without one,
// their presentation time is just presentation_time_delta.
func Parse(data []byte, options ...ParseOption) ([]Event, error) {
	cfg, err := newParseConfig(options)
	if err != nil {
		return nil, err
	}

	var events []Event
	err = walkBoxes(data, 0, 0, func(payload []byte, offset int64) error {
		event, err := parseEventPayload(payload, cfg, offset)
		if err != nil {
			return err
		}
		events = append(events, event)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

// ParseEventMessage parses a buffer whose first box is an emsg. Any remaining
// bytes after that first box are ignored.
func ParseEventMessage(data []byte, options ...ParseOption) (Event, error) {
	cfg, err := newParseConfig(options)
	if err != nil {
		return Event{}, err
	}
	if len(data) == 0 {
		return Event{}, &ParseError{Offset: 0, Err: ErrTruncated}
	}

	header, err := readBoxHeader(data)
	if err != nil {
		return Event{}, &ParseError{Offset: 0, Err: err}
	}
	if header.typ != "emsg" {
		return Event{}, &ParseError{Offset: 4, Err: fmt.Errorf("%w: got %q", ErrInvalidBox, header.typ)}
	}
	payload := data[header.headerSize:header.size]
	return parseEventPayload(payload, cfg, header.payloadOffset)
}

// ParseEvent is an alias for ParseEventMessage.
func ParseEvent(data []byte, options ...ParseOption) (Event, error) {
	return ParseEventMessage(data, options...)
}

func newParseConfig(options []ParseOption) (parseConfig, error) {
	var cfg parseConfig
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(&cfg); err != nil {
			return parseConfig{}, err
		}
	}
	return cfg, nil
}

type boxHeader struct {
	typ           string
	size          uint64
	headerSize    uint64
	payloadOffset int64
}

func readBoxHeader(data []byte) (boxHeader, error) {
	if len(data) < 8 {
		return boxHeader{}, ErrTruncated
	}
	size := uint64(binary.BigEndian.Uint32(data[0:4]))
	typ := string(data[4:8])
	headerSize := uint64(8)

	if size == 1 {
		if len(data) < 16 {
			return boxHeader{}, ErrTruncated
		}
		size = binary.BigEndian.Uint64(data[8:16])
		headerSize = 16
	}
	if typ == "uuid" {
		if len(data) < int(headerSize)+16 {
			return boxHeader{}, ErrTruncated
		}
		headerSize += 16
	}
	if size == 0 {
		size = uint64(len(data))
	}
	if size < headerSize {
		return boxHeader{}, fmt.Errorf("%w: box size %d is smaller than header %d", ErrInvalidBox, size, headerSize)
	}
	if size > uint64(len(data)) {
		return boxHeader{}, fmt.Errorf("%w: box declares %d bytes, only %d remain", ErrTruncated, size, len(data))
	}
	return boxHeader{
		typ:           typ,
		size:          size,
		headerSize:    headerSize,
		payloadOffset: int64(headerSize),
	}, nil
}

func walkBoxes(data []byte, baseOffset int64, depth int, emit func([]byte, int64) error) error {
	if depth > 32 {
		return &ParseError{Offset: baseOffset, Err: fmt.Errorf("%w: nesting too deep", ErrInvalidBox)}
	}
	for len(data) > 0 {
		header, err := readBoxHeader(data)
		if err != nil {
			return &ParseError{Offset: baseOffset, Err: err}
		}
		payloadStart := int(header.headerSize)
		payloadEnd := int(header.size)
		payload := data[payloadStart:payloadEnd]

		switch {
		case header.typ == "emsg":
			if err := emit(payload, baseOffset+int64(payloadStart)); err != nil {
				return err
			}
		case isContainer(header.typ):
			if err := walkBoxes(payload, baseOffset+int64(payloadStart), depth+1, emit); err != nil {
				return err
			}
		}

		data = data[payloadEnd:]
		baseOffset += int64(payloadEnd)
	}
	return nil
}

func isContainer(typ string) bool {
	switch typ {
	case "moof", "traf", "mvex", "moov", "trak", "mdia", "minf", "stbl", "edts", "dinf":
		return true
	default:
		return false
	}
}

func parseEventPayload(payload []byte, cfg parseConfig, offset int64) (Event, error) {
	if len(payload) < 4 {
		return Event{}, &ParseError{Offset: offset, Err: ErrTruncated}
	}

	version := payload[0]
	position := 4
	scheme, next, err := readCString(payload, position)
	if err != nil {
		return Event{}, &ParseError{Offset: offset + int64(position), Err: err}
	}
	position = next
	value, next, err := readCString(payload, position)
	if err != nil {
		return Event{}, &ParseError{Offset: offset + int64(position), Err: err}
	}
	position = next

	if len(payload)-position < 4 {
		return Event{}, &ParseError{Offset: offset + int64(position), Err: ErrTruncated}
	}
	timescale := binary.BigEndian.Uint32(payload[position : position+4])
	position += 4
	if timescale == 0 {
		return Event{}, &ParseError{Offset: offset + int64(position-4), Err: ErrInvalidTimescale}
	}

	event := Event{
		Scheme:    scheme,
		Value:     value,
		Timescale: timescale,
		Version:   version,
	}

	switch version {
	case 0:
		if len(payload)-position < 12 {
			return Event{}, &ParseError{Offset: offset + int64(position), Err: ErrTruncated}
		}
		event.PresentationTimeDelta = binary.BigEndian.Uint32(payload[position : position+4])
		position += 4
		event.Duration = uint64(binary.BigEndian.Uint32(payload[position : position+4]))
		position += 4
		event.ID = binary.BigEndian.Uint32(payload[position : position+4])
		position += 4

		event.PresentationTime = uint64(event.PresentationTimeDelta)
		if cfg.hasSegmentStart {
			start, err := convertTicks(cfg.segmentStart.Value, cfg.segmentStart.Timescale, timescale)
			if err != nil {
				return Event{}, &ParseError{Offset: offset, Err: err}
			}
			if uint64(event.PresentationTimeDelta) > math.MaxUint64-start {
				return Event{}, &ParseError{Offset: offset, Err: ErrTimeOverflow}
			}
			event.PresentationTime = start + uint64(event.PresentationTimeDelta)
		}
	case 1:
		if len(payload)-position < 16 {
			return Event{}, &ParseError{Offset: offset + int64(position), Err: ErrTruncated}
		}
		event.PresentationTime = binary.BigEndian.Uint64(payload[position : position+8])
		position += 8
		event.Duration = uint64(binary.BigEndian.Uint32(payload[position : position+4]))
		position += 4
		event.ID = binary.BigEndian.Uint32(payload[position : position+4])
		position += 4
	default:
		return Event{}, &ParseError{
			Offset: offset,
			Err:    fmt.Errorf("%w: %d", ErrUnsupportedVersion, version),
		}
	}

	event.Data = append([]byte(nil), payload[position:]...)
	return event, nil
}

func readCString(data []byte, start int) (string, int, error) {
	if start > len(data) {
		return "", start, ErrTruncated
	}
	end := bytes.IndexByte(data[start:], 0)
	if end < 0 {
		return "", start, ErrMalformedString
	}
	end += start
	return string(data[start:end]), end + 1, nil
}

func convertTicks(value uint64, from, to uint32) (uint64, error) {
	if from == 0 || to == 0 {
		return 0, ErrInvalidTimescale
	}
	if from == to {
		return value, nil
	}

	numerator := new(big.Int).SetUint64(value)
	numerator.Mul(numerator, new(big.Int).SetUint64(uint64(to)))
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(numerator, new(big.Int).SetUint64(uint64(from)), remainder)
	if remainder.Sign() != 0 {
		return 0, ErrInexactBaseTime
	}
	if !quotient.IsUint64() {
		return 0, ErrTimeOverflow
	}
	return quotient.Uint64(), nil
}
