package psipmap

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestWriteTextAndJSON(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(5, 0x0100, 0x0100, 0, []elementaryStream{
		{StreamType: 0x81, PID: 0x0101, Descriptors: []descriptor{{Tag: 0x0A, Payload: []byte{'s', 'p', 'a', 0}}}},
	})
	sls := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x81, PID: 0x0101, Language: "eng"},
	})
	vct := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "TEST", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: sls}},
	}})
	report, err := Analyze(makeTSPackets(pat, pmt, vct), Options{})
	if err != nil {
		t.Fatal(err)
	}

	var text bytes.Buffer
	if err := WriteText(&text, report); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"Programs:", "Sources:", "Audio language references:", "Edges:", "Conflicts:"} {
		if !strings.Contains(text.String(), marker) {
			t.Fatalf("text output lacks %q:\n%s", marker, text.String())
		}
	}
	if !strings.Contains(text.String(), "audio_language_mismatch") {
		t.Fatalf("text output lacks mismatch:\n%s", text.String())
	}

	var encoded bytes.Buffer
	if err := WriteJSON(&encoded, report); err != nil {
		t.Fatal(err)
	}
	var decoded Report
	if err := json.Unmarshal(encoded.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.TransportStreamID != tsid || len(decoded.Tables) != 3 {
		t.Fatalf("decoded report = %#v", decoded)
	}
}
