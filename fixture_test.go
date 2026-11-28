package psipmap

import (
	"bytes"
	"encoding/binary"
	"sort"
	"testing"
)

func makeLongSection(tableID uint8, extension uint16, version uint8, current bool,
	sectionNumber, lastSection uint8, payload []byte) []byte {
	sectionLength := len(payload) + 9
	header := make([]byte, 8)
	header[0] = tableID
	header[1] = 0x80 | byte(sectionLength>>8)
	if tableID == 0xC8 || tableID == 0xC9 {
		header[1] |= 0x40
	}
	header[2] = byte(sectionLength)
	binary.BigEndian.PutUint16(header[3:5], extension)
	header[5] = version<<1 | 0xC0
	if current {
		header[5] |= 1
	}
	header[6] = sectionNumber
	header[7] = lastSection
	section := append(header, payload...)
	crc := crc32MPEG(section)
	section = append(section, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	return section
}

func makePAT(tsid uint16, version uint8, programs map[uint16]uint16) []byte {
	var payload []byte
	numbers := make([]int, 0, len(programs))
	for program := range programs {
		numbers = append(numbers, int(program))
	}
	sortInts(numbers)
	for _, number := range numbers {
		pid := programs[uint16(number)]
		payload = append(payload, byte(number>>8), byte(number))
		payload = append(payload, byte(0xE0|(pid>>8)), byte(pid))
	}
	return makeLongSection(0x00, tsid, version, true, 0, 0, payload)
}

func iso639Descriptor(language string) []byte {
	return []byte{0x0A, 0x04, language[0], language[1], language[2], 0x00}
}

func makePMT(program, pmtPID, pcrPID uint16, version uint8,
	streams []elementaryStream) []byte {
	payload := []byte{
		byte(0xE0 | pcrPID>>8), byte(pcrPID),
		0xF0, 0x00,
	}
	for _, stream := range streams {
		var descData []byte
		for _, desc := range stream.Descriptors {
			descData = append(descData, desc.Tag, byte(len(desc.Payload)))
			descData = append(descData, desc.Payload...)
		}
		payload = append(payload, stream.StreamType)
		payload = append(payload, byte(0xE0|stream.PID>>8), byte(stream.PID))
		payload = append(payload, byte(0xF0|len(descData)>>8), byte(len(descData)))
		payload = append(payload, descData...)
	}
	return makeLongSection(0x02, program, version, true, 0, 0, payload)
}

func makeSLSPayload(pcrPID uint16, entries []serviceLocationEntry) []byte {
	payload := []byte{byte(0xE0 | pcrPID>>8), byte(pcrPID), byte(len(entries))}
	for _, entry := range entries {
		payload = append(payload, entry.StreamType)
		payload = append(payload, byte(0xE0|entry.PID>>8), byte(entry.PID))
		language := entry.Language
		if language == "" {
			language = "000"
		}
		payload = append(payload, language[0], language[1], language[2])
	}
	return payload
}

func makeVCT(tsid uint16, version uint8, tableID uint8, channels []vctChannel) []byte {
	return makeLongSection(tableID, tsid, version, true, 0, 0, makeVCTPayload(channels))
}

func makeVCTPayload(channels []vctChannel) []byte {
	payload := []byte{0x00, byte(len(channels))}
	for _, channel := range channels {
		fixed := make([]byte, 32)
		writeShortName(fixed[:14], channel.ShortName)
		fixed[14] = 0xF0 | byte(channel.Major>>6)
		fixed[15] = byte(channel.Major<<2) | byte(channel.Minor>>8)
		fixed[16] = byte(channel.Minor)
		fixed[17] = channel.ModulationMode
		binary.BigEndian.PutUint32(fixed[18:22], channel.Carrier)
		binary.BigEndian.PutUint16(fixed[22:24], channel.ChannelTSID)
		binary.BigEndian.PutUint16(fixed[24:26], channel.ProgramNumber)
		fixed[26] = 0x0E
		fixed[27] = channel.ServiceType
		binary.BigEndian.PutUint16(fixed[28:30], channel.SourceID)

		var descData []byte
		for _, desc := range channel.Descriptors {
			descData = append(descData, desc.Tag, byte(len(desc.Payload)))
			descData = append(descData, desc.Payload...)
		}
		fixed[30] = 0xFC | byte(len(descData)>>8)
		fixed[31] = byte(len(descData))
		payload = append(payload, fixed...)
		payload = append(payload, descData...)
	}
	payload = append(payload, 0xFC, 0x00)
	return payload
}

func writeShortName(dst []byte, name string) {
	for index := 0; index < 7; index++ {
		var value uint16
		if index < len(name) {
			value = uint16(name[index])
		}
		binary.BigEndian.PutUint16(dst[index*2:index*2+2], value)
	}
}

func makeTSPackets(sections ...[]byte) []byte {
	var result []byte
	for _, section := range sections {
		pid := uint16(0)
		if section[0] == 0x02 {
			pid = 0x0100
		} else if section[0] == 0xC8 || section[0] == 0xC9 {
			pid = psipBasePID
		}
		first := true
		for len(section) > 0 {
			packet := bytes.Repeat([]byte{0xFF}, 188)
			packet[0] = 0x47
			if first {
				packet[1] = 0x40
			}
			packet[1] |= byte(pid >> 8)
			packet[2] = byte(pid)
			packet[3] = 0x10
			capacity := 184
			if first {
				packet[4] = 0x00
				capacity = 183
			}
			copy(packet[188-capacity:], section)
			if len(section) > capacity {
				section = section[capacity:]
			} else {
				section = nil
			}
			result = append(result, packet...)
			first = false
		}
	}
	return result
}

func sortInts(values []int) {
	sort.Ints(values)
}

func TestAnalyzeMatchingGraph(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(5, 0x0100, 0x0100, 0, []elementaryStream{
		{StreamType: 0x02, PID: 0x0100},
		{StreamType: 0x81, PID: 0x0101, Descriptors: []descriptor{{Tag: 0x0A, Payload: []byte{'e', 'n', 'g', 0}}}},
	})
	sls := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x02, PID: 0x0100},
		{StreamType: 0x81, PID: 0x0101, Language: "eng"},
	})
	vct := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "TEST", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: sls}},
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(pat, pmt, vct), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Graph.Programs) != 1 || report.Graph.Programs[0].Number != 5 {
		t.Fatalf("programs = %#v", report.Graph.Programs)
	}
	if len(report.Graph.Sources) != 1 || report.Graph.Sources[0].ID != 7 {
		t.Fatalf("sources = %#v", report.Graph.Sources)
	}
	if len(report.Conflicts) != 0 {
		t.Fatalf("unexpected conflicts: %#v", report.Conflicts)
	}
}

func TestAudioLanguageMismatch(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(5, 0x0100, 0x0100, 0, []elementaryStream{
		{StreamType: 0x81, PID: 0x0101, Descriptors: []descriptor{{Tag: 0x0A, Payload: []byte{'e', 'n', 'g', 0}}}},
	})
	sls := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x81, PID: 0x0101, Language: "spa"},
	})
	vct := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "TEST", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: sls}},
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(pat, pmt, vct), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasConflict(report, "audio_language_mismatch") {
		t.Fatalf("missing audio_language_mismatch: %#v", report.Conflicts)
	}
	if len(report.Graph.Audio) < 2 {
		t.Fatalf("audio references = %#v", report.Graph.Audio)
	}
}

func TestProgramMismatch(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(6, 0x0100, 0x0100, 0, []elementaryStream{{StreamType: 0x02, PID: 0x0100}})
	vct := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "TEST", Major: 6, Minor: 1, ChannelTSID: tsid, ProgramNumber: 6,
		ServiceType: 0x02, SourceID: 8,
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(pat, pmt, vct), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasConflict(report, "pmt_program_mismatch") {
		t.Fatalf("missing pmt_program_mismatch: %#v", report.Conflicts)
	}
	if !hasConflict(report, "psip_program_not_in_pat") {
		t.Fatalf("missing psip_program_not_in_pat: %#v", report.Conflicts)
	}
}

func TestStreamTypeMismatch(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(5, 0x0100, 0x0100, 0, []elementaryStream{
		{StreamType: 0x81, PID: 0x0101, Descriptors: []descriptor{{Tag: 0x0A, Payload: []byte{'e', 'n', 'g', 0}}}},
	})
	sls := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x0F, PID: 0x0101, Language: "eng"},
	})
	vct := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "TEST", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: sls}},
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(pat, pmt, vct), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasConflict(report, "stream_type_mismatch") {
		t.Fatalf("missing stream_type_mismatch: %#v", report.Conflicts)
	}
	if hasConflict(report, "audio_language_mismatch") {
		t.Fatalf("unexpected language mismatch: %#v", report.Conflicts)
	}
}

func TestUpdatedVCTAndStaleRepeat(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(5, 0x0100, 0x0100, 0, []elementaryStream{
		{StreamType: 0x81, PID: 0x0101, Descriptors: []descriptor{{Tag: 0x0A, Payload: []byte{'e', 'n', 'g', 0}}}},
	})
	oldSLS := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x81, PID: 0x0101, Language: "spa"},
	})
	newSLS := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x81, PID: 0x0101, Language: "eng"},
	})
	oldVCT := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "OLD", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: oldSLS}},
	}})
	newVCT := makeVCT(tsid, 1, 0xC8, []vctChannel{{
		ShortName: "NEW", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: newSLS}},
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(pat, pmt, oldVCT, newVCT, oldVCT), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var currentVCT, oldTable bool
	for _, ref := range report.Tables {
		if ref.Kind != TableTVCT {
			continue
		}
		switch ref.Status {
		case StatusCurrent:
			currentVCT = ref.Version == 1
		case StatusSuperseded:
			oldTable = ref.Version == 0 && ref.StaleRepeated
		}
	}
	if !currentVCT || !oldTable {
		t.Fatalf("table statuses = %#v", report.Tables)
	}
	if !hasConflict(report, "stale_table_repeated") {
		t.Fatalf("missing stale table conflict: %#v", report.Conflicts)
	}
	if hasConflict(report, "audio_language_mismatch") {
		t.Fatalf("current updated table should not report old language mismatch: %#v", report.Conflicts)
	}
	if len(report.Transitions) != 1 || len(report.Transitions[0].Changes) == 0 {
		t.Fatalf("transitions = %#v", report.Transitions)
	}
}

func TestStaleOldTableArrivesAfterUpdate(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{5: 0x0100})
	pmt := makePMT(5, 0x0100, 0x0100, 0, []elementaryStream{
		{StreamType: 0x81, PID: 0x0101, Descriptors: []descriptor{{Tag: 0x0A, Payload: []byte{'e', 'n', 'g', 0}}}},
	})
	oldSLS := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x81, PID: 0x0101, Language: "spa"},
	})
	newSLS := makeSLSPayload(0x0100, []serviceLocationEntry{
		{StreamType: 0x81, PID: 0x0101, Language: "eng"},
	})
	oldVCT := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "OLD", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: oldSLS}},
	}})
	newVCT := makeVCT(tsid, 1, 0xC8, []vctChannel{{
		ShortName: "NEW", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
		Descriptors: []descriptor{{Tag: 0xA1, Payload: newSLS}},
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(pat, pmt, newVCT, oldVCT), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var selectedVersion uint8 = 255
	for _, ref := range report.Tables {
		if ref.Kind == TableTVCT && ref.Status == StatusCurrent {
			selectedVersion = ref.Version
		}
	}
	if selectedVersion != 1 {
		t.Fatalf("selected stale VCT v%d instead of v1: %#v", selectedVersion, report.Tables)
	}
	if !hasConflict(report, "stale_table_repeated") {
		t.Fatalf("missing stale table conflict: %#v", report.Conflicts)
	}
	if hasConflict(report, "audio_language_mismatch") {
		t.Fatalf("stale old table leaked into current graph: %#v", report.Conflicts)
	}
}

func TestVersionWrap(t *testing.T) {
	tsid := uint16(1)
	oldVCT := makeVCT(tsid, 31, 0xC8, []vctChannel{{
		ShortName: "OLD", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
	}})
	newVCT := makeVCT(tsid, 0, 0xC8, []vctChannel{{
		ShortName: "NEW", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
	}})
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(oldVCT, newVCT), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var selectedVersion uint8 = 255
	for _, ref := range report.Tables {
		if ref.Kind == TableTVCT && ref.Status == StatusCurrent {
			selectedVersion = ref.Version
		}
	}
	if selectedVersion != 0 {
		t.Fatalf("version wrap selected v%d", selectedVersion)
	}
}

func TestMultiSectionVCT(t *testing.T) {
	tsid := uint16(1)
	first := makeLongSection(0xC8, tsid, 0, true, 0, 1, makeVCTPayload([]vctChannel{{
		ShortName: "ONE", Major: 5, Minor: 1, ChannelTSID: tsid, ProgramNumber: 5,
		ServiceType: 0x02, SourceID: 7,
	}}))
	second := makeLongSection(0xC8, tsid, 0, true, 1, 1, makeVCTPayload([]vctChannel{{
		ShortName: "TWO", Major: 6, Minor: 1, ChannelTSID: tsid, ProgramNumber: 6,
		ServiceType: 0x02, SourceID: 8,
	}}))
	report, err := AnalyzeTransportStreamBytes(makeTSPackets(first, second), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Graph.Programs) != 2 {
		t.Fatalf("programs = %#v", report.Graph.Programs)
	}
	for _, ref := range report.Tables {
		if ref.Kind == TableTVCT && ref.Status == StatusCurrent && ref.Sections != "0,1/1" {
			t.Fatalf("multi-section table = %#v", ref)
		}
	}
}

func TestM2TSLayout(t *testing.T) {
	tsid := uint16(1)
	pat := makePAT(tsid, 0, map[uint16]uint16{})
	ts := makeTSPackets(pat, pat)
	packets := len(ts) / tsPacketSize
	var m2ts []byte
	for index := 0; index < packets; index++ {
		m2ts = append(m2ts, 0, 0, 0, 0)
		m2ts = append(m2ts, ts[index*tsPacketSize:(index+1)*tsPacketSize]...)
	}
	report, err := AnalyzeTransportStreamBytes(m2ts, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Packets != packets {
		t.Fatalf("packets = %d, want %d", report.Packets, packets)
	}
}

func TestAC3DescriptorLanguage(t *testing.T) {
	// sample_rate=0, bsid=0, bitrate=0, surround=0, bsmod=0,
	// channels=2, full_svc=1, langcod=0xff, mainid byte=0,
	// empty text, primary language present, language=eng.
	payload := []byte{0x00, 0x00, 0x05, 0xFF, 0x00, 0x00, 0x80, 'e', 'n', 'g'}
	refs := extractLanguages([]descriptor{{Tag: 0x81, Payload: payload}})
	if len(refs) != 1 || refs[0].Code != "eng" || refs[0].Role != "ac3-primary" {
		t.Fatalf("AC-3 languages = %#v", refs)
	}
}

func hasConflict(report *Report, kind string) bool {
	for _, conflict := range report.Conflicts {
		if conflict.Kind == kind {
			return true
		}
	}
	return false
}
