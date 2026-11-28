package psipmap

import (
	"fmt"
	"sort"
	"strings"
)

type conflictBuilder struct {
	items []Conflict
	seen  map[string]bool
}

func (b *conflictBuilder) add(kind, key string, severity Severity, message string,
	programs, sourceIDs []uint16, pids []uint16, languages []string, tables []TableRef) {
	id := kind + "/" + key
	if b.seen[id] {
		return
	}
	b.seen[id] = true
	b.items = append(b.items, Conflict{
		ID:        id,
		Kind:      kind,
		Severity:  severity,
		Message:   message,
		Programs:  uniqueUint16(programs),
		SourceIDs: uniqueUint16(sourceIDs),
		PIDs:      uniqueUint16(pids),
		Languages: uniqueStrings(languages),
		Tables:    tables,
	})
}

func detectConflicts(state *analysisData) []Conflict {
	builder := &conflictBuilder{seen: make(map[string]bool)}
	refsByID := make(map[string]TableRef, len(state.Selection.Refs))
	for _, ref := range state.Selection.Refs {
		refsByID[ref.ID] = ref
	}
	refFor := func(group *tableGroup) TableRef {
		if ref, ok := refsByID[group.tableRef(StatusCurrent, "").ID]; ok {
			return ref
		}
		return group.tableRef(StatusCurrent, "")
	}

	detectStructuralConflicts(state, builder, refFor)
	detectVCTConflicts(state, builder, refFor)
	detectAudioConflicts(state, builder, refFor)
	detectVersionConflicts(state, builder)
	return builder.items
}

func detectStructuralConflicts(state *analysisData, b *conflictBuilder, refFor func(*tableGroup) TableRef) {
	if state.PrimaryPAT == nil {
		b.add("missing_pat", "current", SeverityError,
			"no complete current PAT was observed; program numbers cannot be routed",
			nil, nil, nil, nil, nil)
	} else {
		routes := state.PATPrograms
		programSeen := make(map[uint16]int)
		pidPrograms := make(map[uint16][]uint16)
		for _, route := range routes {
			if route.Number == 0 {
				continue
			}
			programSeen[route.Number]++
			pidPrograms[route.PID] = append(pidPrograms[route.PID], route.Number)
		}
		for program, count := range programSeen {
			if count > 1 {
				b.add("duplicate_pat_program", fmt.Sprintf("program=%d", program), SeverityError,
					fmt.Sprintf("PAT declares program %d %d times", program, count),
					[]uint16{program}, nil, nil, nil, []TableRef{refFor(state.PrimaryPAT)})
			}
		}
		for pid, programs := range pidPrograms {
			programs = uniqueUint16(programs)
			if len(programs) > 1 {
				b.add("pat_pid_collision", fmt.Sprintf("pid=0x%04x", pid), SeverityError,
					fmt.Sprintf("PMT PID 0x%04x is routed from multiple programs: %s", pid, uint16List(programs)),
					programs, nil, []uint16{pid}, nil, []TableRef{refFor(state.PrimaryPAT)})
			}
		}

		for _, route := range routes {
			if route.Number == 0 {
				continue
			}
			pmt := state.PMTByPID[route.PID]
			if pmt == nil {
				b.add("pmt_missing", fmt.Sprintf("program=%d/pid=0x%04x", route.Number, route.PID), SeverityError,
					fmt.Sprintf("PAT routes program %d to PMT PID 0x%04x, but no complete current PMT was observed",
						route.Number, route.PID),
					[]uint16{route.Number}, nil, []uint16{route.PID}, nil, []TableRef{refFor(state.PrimaryPAT)})
				continue
			}
			if pmt.Extension != route.Number {
				b.add("pmt_program_mismatch", fmt.Sprintf("pat=%d/pmt=%d/pid=0x%04x", route.Number, pmt.Extension, route.PID),
					SeverityError,
					fmt.Sprintf("PAT routes program %d to PID 0x%04x, but the PMT declares program %d",
						route.Number, route.PID, pmt.Extension),
					[]uint16{route.Number, pmt.Extension}, nil, []uint16{route.PID}, nil,
					[]TableRef{refFor(state.PrimaryPAT), refFor(pmt)})
			}
		}
	}

	for _, pmt := range state.PMTs {
		routed := false
		for _, route := range state.PATPrograms {
			if route.PID == pmt.PID {
				routed = true
				break
			}
		}
		if !routed {
			b.add("pmt_not_routed", fmt.Sprintf("pid=0x%04x/program=%d", pmt.PID, pmt.Extension),
				SeverityWarning,
				fmt.Sprintf("current PMT declares program %d on PID 0x%04x, but the current PAT does not route that PID",
					pmt.Extension, pmt.PID),
				[]uint16{pmt.Extension}, nil, []uint16{pmt.PID}, nil, []TableRef{refFor(pmt)})
		}
	}
}

func detectVCTConflicts(state *analysisData, b *conflictBuilder, refFor func(*tableGroup) TableRef) {
	active := activeLocalChannels(state)
	if len(active) == 0 {
		if state.PrimaryPAT != nil {
			b.add("missing_vct", "current", SeverityWarning,
				"no active local virtual channel was found in the current VCT",
				nil, nil, nil, nil, nil)
		}
		return
	}

	routeByProgram := make(map[uint16]patProgram)
	for _, route := range state.PATPrograms {
		routeByProgram[route.Number] = route
	}
	channelByProgram := make(map[uint16][]channelInstance)
	sourceChannels := make(map[uint16][]channelInstance)
	allTables := make([]TableRef, 0, len(active))
	for _, item := range active {
		channelByProgram[item.Channel.ProgramNumber] = append(channelByProgram[item.Channel.ProgramNumber], item)
		sourceChannels[item.Channel.SourceID] = append(sourceChannels[item.Channel.SourceID], item)
		allTables = append(allTables, refFor(item.Group))
	}

	for program, channels := range channelByProgram {
		var sources []uint16
		if len(channels) > 1 {
			var channelsText []string
			for _, item := range channels {
				sources = append(sources, item.Channel.SourceID)
				channelsText = append(channelsText,
					fmt.Sprintf("%d.%d", item.Channel.Major, item.Channel.Minor))
			}
			b.add("program_number_collision", fmt.Sprintf("program=%d", program), SeverityError,
				fmt.Sprintf("program %d is claimed by virtual channels %s",
					program, strings.Join(channelsText, ", ")),
				[]uint16{program}, sources, nil, nil, allTables)
		} else {
			sources = append(sources, channels[0].Channel.SourceID)
		}
		if _, present := routeByProgram[program]; !present {
			b.add("psip_program_not_in_pat", fmt.Sprintf("program=%d", program), SeverityError,
				fmt.Sprintf("VCT associates program %d with a local virtual channel, but the current PAT has no such program",
					program),
				[]uint16{program}, sources, nil, nil, allTables)
			continue
		}
	}

	for program, route := range routeByProgram {
		if program == 0 {
			continue
		}
		if len(channelByProgram[program]) == 0 {
			b.add("pat_program_not_in_vct", fmt.Sprintf("program=%d", program), SeverityWarning,
				fmt.Sprintf("PAT/PMT route for program %d has no matching current local VCT channel", program),
				[]uint16{program}, nil, []uint16{route.PID}, nil,
				[]TableRef{refFor(state.PrimaryPAT)})
		}
	}

	for sourceID, channels := range sourceChannels {
		if sourceID == 0 && channels[0].Group.Kind == TableTVCT {
			b.add("invalid_source_id", "source=0", SeverityWarning,
				"TVCT uses reserved source_id 0; the channel has no reliable EPG/audio linkage",
				nil, []uint16{0}, nil, nil, allTables)
		}
		if len(channels) > 1 {
			var programs []uint16
			var channelNames []string
			for _, item := range channels {
				programs = append(programs, item.Channel.ProgramNumber)
				channelNames = append(channelNames, fmt.Sprintf("%d.%d", item.Channel.Major, item.Channel.Minor))
			}
			b.add("source_id_reused", fmt.Sprintf("source=%d", sourceID), SeverityWarning,
				fmt.Sprintf("source_id %d is shared by channels %s; verify this is an intentional NVOD/time-shift group",
					sourceID, strings.Join(channelNames, ", ")),
				uniqueUint16(programs), []uint16{sourceID}, nil, nil, allTables)
		}
	}
}

func detectVersionConflicts(state *analysisData, b *conflictBuilder) {
	refByID := make(map[string]TableRef)
	for _, ref := range state.Selection.Refs {
		refByID[ref.ID] = ref
	}
	for _, ref := range state.Selection.Refs {
		if !ref.StaleRepeated {
			continue
		}
		key := tableRefIdentity(ref)
		tables := []TableRef{ref}
		if current, ok := refByID[ref.SupersededBy]; ok {
			tables = append(tables, current)
		}
		b.add("stale_table_repeated", key, SeverityWarning,
			fmt.Sprintf("old %s v%d was still observed after its replacement started; a receiver may briefly use stale mappings",
				ref.Kind, ref.Version),
			nil, nil, []uint16{ref.PID}, nil, tables)
	}
	for _, transition := range state.Selection.Transitions {
		if !transition.Stale {
			continue
		}
		b.add("stale_table_repeated", transition.Key, SeverityWarning,
			fmt.Sprintf("old %s v%d was still observed after new v%d started; a receiver may briefly use stale mappings",
				transition.Old.Kind, transition.Old.Version, transition.New.Version),
			nil, nil, []uint16{transition.Old.PID}, nil,
			[]TableRef{transition.Old, transition.New})
	}
	for _, group := range state.Selection.Groups {
		if group.complete() || !group.CurrentNext {
			continue
		}
		b.add("incomplete_table_update", group.key(), SeverityWarning,
			fmt.Sprintf("%s v%d is incomplete (%s); it was not used for the current graph",
				group.Kind, group.Version, group.sectionText()),
			nil, nil, []uint16{group.PID}, nil,
			[]TableRef{group.tableRef(StatusIncomplete, "")})
	}
}

func tableRefIdentity(ref TableRef) string {
	switch ref.Kind {
	case TablePAT:
		return fmt.Sprintf("PAT/tsid=0x%04x", ref.Extension)
	case TablePMT:
		return fmt.Sprintf("PMT/pid=0x%04x", ref.PID)
	default:
		return fmt.Sprintf("%s/tsid=0x%04x", ref.Kind, ref.Extension)
	}
}

func activeLocalChannels(state *analysisData) []channelInstance {
	var active []channelInstance
	for _, item := range state.Channels {
		channel := item.Channel
		if channel.ChannelTSID != state.PrimaryTSID {
			continue
		}
		if channel.ServiceType == 0x01 || channel.ProgramNumber == 0 || channel.ProgramNumber == 0xFFFF {
			continue
		}
		active = append(active, item)
	}
	return active
}

func uniqueUint16(values []uint16) []uint16 {
	var result []uint16
	seen := make(map[uint16]bool, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func uniqueStrings(values []string) []string {
	var result []string
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}

func uint16List(values []uint16) string {
	parts := make([]string, 0, len(values))
	for _, value := range uniqueUint16(values) {
		parts = append(parts, fmt.Sprint(value))
	}
	return strings.Join(parts, ", ")
}
