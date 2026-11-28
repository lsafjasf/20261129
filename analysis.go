package psipmap

import (
	"fmt"
	"sort"
)

type channelInstance struct {
	Group   *tableGroup
	Channel vctChannel
}

type analysisData struct {
	Selection   tableSelection
	PrimaryPAT  *tableGroup
	PrimaryTSID uint16
	PATPrograms []patProgram
	Channels    []channelInstance
	PMTs        []*tableGroup
	PMTByPID    map[uint16]*tableGroup
	Diagnostics []Diagnostic
}

func analyzeCapture(cap *capture, opts Options) (*Report, error) {
	parsed, parseDiagnostics := parseRawSections(cap.RawSections, opts)
	groups := groupSections(parsed)
	selection := selectTables(groups)
	state := collectAnalysisData(selection)
	state.Diagnostics = append(state.Diagnostics, cap.Diagnostics...)
	state.Diagnostics = append(state.Diagnostics, parseDiagnostics...)

	report := &Report{
		Packets:           cap.Packets,
		TransportStreamID: state.PrimaryTSID,
		Tables:            selection.Refs,
		Graph:             buildGraph(state),
		Transitions:       selection.Transitions,
		Diagnostics:       state.Diagnostics,
	}
	report.Conflicts = detectConflicts(state)
	sort.SliceStable(report.Conflicts, func(i, j int) bool {
		if report.Conflicts[i].Severity != report.Conflicts[j].Severity {
			return report.Conflicts[i].Severity == SeverityError
		}
		return report.Conflicts[i].ID < report.Conflicts[j].ID
	})
	return report, nil
}

func collectAnalysisData(selection tableSelection) *analysisData {
	state := &analysisData{
		Selection: selection,
		PMTByPID:  make(map[uint16]*tableGroup),
	}
	groups := make([]*tableGroup, 0, len(selection.Current))
	for _, group := range selection.Current {
		groups = append(groups, group)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].FirstPacket != groups[j].FirstPacket {
			return groups[i].FirstPacket < groups[j].FirstPacket
		}
		return groups[i].key() < groups[j].key()
	})

	var patGroups []*tableGroup
	var vctGroups []*tableGroup
	for _, group := range groups {
		switch group.Kind {
		case TablePAT:
			patGroups = append(patGroups, group)
		case TablePMT:
			state.PMTs = append(state.PMTs, group)
			state.PMTByPID[group.PID] = group
		case TableTVCT, TableCVCT:
			vctGroups = append(vctGroups, group)
		}
	}

	if len(patGroups) > 0 {
		state.PrimaryPAT = patGroups[0]
		state.PrimaryTSID = state.PrimaryPAT.Extension
		if len(patGroups) > 1 {
			state.Diagnostics = append(state.Diagnostics, Diagnostic{
				Severity: SeverityWarning,
				Message: fmt.Sprintf("%d current PAT transport_stream_ids observed; using 0x%04x",
					len(patGroups), state.PrimaryTSID),
				Packet: state.PrimaryPAT.FirstPacket,
				PID:    state.PrimaryPAT.PID,
			})
		}
		state.PATPrograms = patPrograms(state.PrimaryPAT)
	}
	if state.PrimaryTSID == 0 && len(vctGroups) > 0 {
		state.PrimaryTSID = vctGroups[0].Extension
	}

	for _, group := range vctGroups {
		if state.PrimaryTSID != 0 && group.Extension != state.PrimaryTSID {
			state.Diagnostics = append(state.Diagnostics, Diagnostic{
				Severity: SeverityWarning,
				Message: fmt.Sprintf("%s transport_stream_id 0x%04x does not match PAT TSID 0x%04x",
					group.Kind, group.Extension, state.PrimaryTSID),
				Packet: group.FirstPacket,
				PID:    group.PID,
			})
			continue
		}
		for _, channel := range vctChannels(group) {
			if channel.Channel.ChannelTSID != state.PrimaryTSID {
				continue
			}
			state.Channels = append(state.Channels, channel)
		}
	}
	sort.SliceStable(state.Channels, func(i, j int) bool {
		left, right := state.Channels[i], state.Channels[j]
		if left.Channel.Major != right.Channel.Major {
			return left.Channel.Major < right.Channel.Major
		}
		if left.Channel.Minor != right.Channel.Minor {
			return left.Channel.Minor < right.Channel.Minor
		}
		if left.Channel.ProgramNumber != right.Channel.ProgramNumber {
			return left.Channel.ProgramNumber < right.Channel.ProgramNumber
		}
		return left.Channel.SourceID < right.Channel.SourceID
	})
	return state
}

func patPrograms(group *tableGroup) []patProgram {
	var programs []patProgram
	for number := uint8(0); number <= group.LastSection; number++ {
		section := group.Sections[number]
		if section == nil || section.PAT == nil {
			continue
		}
		programs = append(programs, section.PAT.Programs...)
	}
	return programs
}

func vctChannels(group *tableGroup) []channelInstance {
	var channels []channelInstance
	for number := uint8(0); number <= group.LastSection; number++ {
		section := group.Sections[number]
		if section == nil || section.VCT == nil {
			continue
		}
		for _, channel := range section.VCT.Channels {
			channels = append(channels, channelInstance{Group: group, Channel: channel})
		}
	}
	return channels
}

func pmtStreams(group *tableGroup) []elementaryStream {
	var streams []elementaryStream
	for number := uint8(0); number <= group.LastSection; number++ {
		section := group.Sections[number]
		if section == nil || section.PMT == nil {
			continue
		}
		streams = append(streams, section.PMT.Streams...)
	}
	return streams
}

func (state *analysisData) tableRef(group *tableGroup) TableRef {
	return group.tableRef(StatusCurrent, "")
}
