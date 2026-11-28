package emsg

import (
	"encoding/binary"
	"errors"
	"reflect"
	"testing"
)

func TestParseVersion1TopLevel(t *testing.T) {
	payload := []byte{0xde, 0xad, 0xbe, 0xef}
	box := buildEMSG(t, 1, "urn:scte:scte35:2014:xml+bin", "ad-1",
		90000, 0, 900000, 180000, 42, payload)

	events, err := Parse(box)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	event := events[0]
	if event.Scheme != "urn:scte:scte35:2014:xml+bin" {
		t.Fatalf("scheme = %q", event.Scheme)
	}
	if event.Value != "ad-1" {
		t.Fatalf("value = %q", event.Value)
	}
	if event.Timescale != 90000 || event.PresentationTime != 900000 {
		t.Fatalf("time = %d/%d", event.PresentationTime, event.Timescale)
	}
	if event.Duration != 180000 || event.ID != 42 || event.Version != 1 {
		t.Fatalf("unexpected event: %+v", event)
	}
	if !reflect.DeepEqual(event.Data, payload) {
		t.Fatalf("data = %x, want %x", event.Data, payload)
	}
}

func TestParseVersion0UsesSegmentStart(t *testing.T) {
	box := buildEMSG(t, 0, "urn:mpeg:dash:event:2012", "subtitle",
		90000, 4500, 0, 9000, 7, []byte("cue"))

	events, err := Parse(box, WithSegmentStartTicks(100000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	event := events[0]
	if event.PresentationTimeDelta != 4500 {
		t.Fatalf("presentation_time_delta = %d", event.PresentationTimeDelta)
	}
	if event.PresentationTime != 9004500 {
		t.Fatalf("presentation time = %d, want 9004500", event.PresentationTime)
	}
	if event.Duration != 9000 {
		t.Fatalf("duration = %d", event.Duration)
	}
}

func TestParseVersion0WithoutBaseKeepsDelta(t *testing.T) {
	box := buildEMSG(t, 0, "scheme", "value", 1000, 250, 0, 0, 1, nil)
	event, err := ParseEventMessage(box)
	if err != nil {
		t.Fatal(err)
	}
	if event.PresentationTime != 250 {
		t.Fatalf("presentation time = %d, want 250", event.PresentationTime)
	}
}

func TestParseFindsNestedEMSGButSkipsMDAT(t *testing.T) {
	inner := buildEMSG(t, 1, "scheme", "nested", 1000, 0, 1500, 500, 3, nil)
	fake := buildEMSG(t, 1, "scheme", "inside-mdat", 1000, 0, 9000, 0, 4, nil)

	segment := joinBoxes(
		buildBox("styp", []byte("msdh")),
		buildBox("moof", joinBoxes(buildBox("mfhd", make([]byte, 8)), buildBox("traf", inner))),
		buildBox("mdat", fake),
	)
	events, err := Parse(segment)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Value != "nested" {
		t.Fatalf("events = %+v", events)
	}
}

func TestParseExtendedSize(t *testing.T) {
	box := buildEMSG(t, 1, "scheme", "large", 1000, 0, 1000, 0, 0, []byte("x"))
	extended := make([]byte, 8, len(box)+8)
	binary.BigEndian.PutUint32(extended[0:4], 1)
	copy(extended[4:8], "emsg")
	var large [8]byte
	binary.BigEndian.PutUint64(large[:], uint64(len(box)+8))
	extended = append(extended, large[:]...)
	extended = append(extended, box[8:]...)

	event, err := ParseEventMessage(extended)
	if err != nil {
		t.Fatal(err)
	}
	if event.Value != "large" {
		t.Fatalf("value = %q", event.Value)
	}
}

func TestParseRejectsMalformedInput(t *testing.T) {
	valid := buildEMSG(t, 1, "scheme", "value", 1000, 0, 1000, 0, 1, nil)

	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "truncated header", data: valid[:4], want: ErrTruncated},
		{name: "truncated payload", data: valid[:len(valid)-4], want: ErrTruncated},
		{name: "unsupported version", data: buildEMSG(t, 2, "s", "v", 1000, 0, 0, 0, 0, nil), want: ErrUnsupportedVersion},
		{name: "zero timescale", data: buildEMSG(t, 1, "s", "v", 0, 0, 0, 0, 0, nil), want: ErrInvalidTimescale},
		{name: "missing terminator", data: buildBox("emsg", []byte{1, 0, 0, 0, 's'}), want: ErrMalformedString},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse(test.data)
			if !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
		})
	}
}

func TestParseRejectsInexactSegmentStart(t *testing.T) {
	box := buildEMSG(t, 0, "s", "v", 3, 1, 0, 0, 0, nil)
	_, err := Parse(box, WithSegmentStartTicks(1, 2))
	if !errors.Is(err, ErrInexactBaseTime) {
		t.Fatalf("err = %v, want %v", err, ErrInexactBaseTime)
	}
}

func TestMediaTimeCompareAcrossTimescales(t *testing.T) {
	a := NewMediaTime(90000, 90000)
	b := NewMediaTime(1000, 1000)
	if a.Compare(b) != 0 {
		t.Fatalf("1s across timescales compared as %d", a.Compare(b))
	}
	if NewMediaTime(90001, 90000).Compare(b) <= 0 {
		t.Fatal("90001/90000 must be after one second")
	}
	if NewMediaTime(999, 1000).Compare(a) >= 0 {
		t.Fatal("0.999s must be before one second")
	}
}

func buildEMSG(t *testing.T, version uint8, scheme, value string, timescale, delta uint32,
	pts uint64, duration uint32, id uint32, data []byte) []byte {
	t.Helper()
	var payload []byte
	payload = append(payload, version, 0, 0, 0)
	payload = append(payload, scheme...)
	payload = append(payload, 0)
	payload = append(payload, value...)
	payload = append(payload, 0)
	payload = appendUint32(payload, timescale)
	if version == 0 {
		payload = appendUint32(payload, delta)
	} else {
		payload = appendUint64(payload, pts)
	}
	payload = appendUint32(payload, duration)
	payload = appendUint32(payload, id)
	payload = append(payload, data...)
	return buildBox("emsg", payload)
}

func buildBox(typ string, payload []byte) []byte {
	box := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint32(box[0:4], uint32(8+len(payload)))
	copy(box[4:8], typ)
	return append(box, payload...)
}

func joinBoxes(boxes ...[]byte) []byte {
	var joined []byte
	for _, box := range boxes {
		joined = append(joined, box...)
	}
	return joined
}

func appendUint32(dst []byte, value uint32) []byte {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], value)
	return append(dst, buf[:]...)
}

func appendUint64(dst []byte, value uint64) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], value)
	return append(dst, buf[:]...)
}
