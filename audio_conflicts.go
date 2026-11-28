package psipmap

import (
	"fmt"
	"sort"
	"strings"
)

type audioComponent struct {
	StreamType uint8
	Languages  []string
}

func detectAudioConflicts(state *analysisData, b *conflictBuilder, refFor func(*tableGroup) TableRef) {
	routeByProgram := make(map[uint16]patProgram)
	for _, route := range state.PATPrograms {
		routeByProgram[route.Number] = route
	}

	for _, item := range activeLocalChannels(state) {
		channel := item.Channel
		sourceID := channel.SourceID
		route, routed := routeByProgram[channel.ProgramNumber]

		if serviceLocationEntryCount(channel.ServiceLocations) == 0 {
			if item.Group.Kind == TableTVCT {
				b.add("missing_service_location", fmt.Sprintf("program=%d/channel=%d.%d", channel.ProgramNumber, channel.Major, channel.Minor),
					SeverityWarning,
					fmt.Sprintf("active TVCT channel %d.%d (program %d) has no service_location_descriptor",
						channel.Major, channel.Minor, channel.ProgramNumber),
					[]uint16{channel.ProgramNumber}, []uint16{sourceID}, nil, nil, []TableRef{refFor(item.Group)})
			}
			continue
		}
		if !routed {
			continue
		}
		pmt := state.PMTByPID[route.PID]
		if pmt == nil {
			continue
		}

		slsByPID := make(map[uint16][]serviceLocationEntry)
		var pcrPID uint16
		var hasPCR bool
		for _, location := range channel.ServiceLocations {
			if !hasPCR {
				pcrPID = location.PCRPID
				hasPCR = true
			}
			for _, entry := range location.Entries {
				slsByPID[entry.PID] = append(slsByPID[entry.PID], entry)
			}
		}
		if hasPCR {
			if pmtPCR, ok := pmtPCRPID(pmt); ok && pmtPCR != pcrPID {
				b.add("pcr_pid_mismatch", fmt.Sprintf("program=%d/pid=0x%04x", channel.ProgramNumber, pcrPID),
					SeverityWarning,
					fmt.Sprintf("VCT SLS PCR_PID is 0x%04x, but PMT program %d uses 0x%04x",
						pcrPID, pmt.Extension, pmtPCR),
					[]uint16{channel.ProgramNumber, pmt.Extension}, []uint16{sourceID},
					[]uint16{pcrPID, pmtPCR}, nil, []TableRef{refFor(item.Group), refFor(pmt)})
			}
		}

		pmtAudio := make(map[uint16]audioComponent)
		for _, stream := range pmtStreams(pmt) {
			if !stream.Audio && len(stream.Languages) == 0 {
				continue
			}
			pmtAudio[stream.PID] = audioComponent{
				StreamType: stream.StreamType,
				Languages:  primaryLanguages(stream.Languages),
			}
		}

		for pid, component := range pmtAudio {
			entries := slsByPID[pid]
			if len(entries) == 0 {
				b.add("audio_component_missing_in_psip",
					fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x", channel.ProgramNumber, channel.Major, channel.Minor, pid),
					SeverityError,
					fmt.Sprintf("PMT audio PID 0x%04x is not present in the VCT service_location_descriptor", pid),
					[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid},
					component.Languages, []TableRef{refFor(item.Group), refFor(pmt)})
				continue
			}
			compareAudioComponent(b, item, pmt, sourceID, pid, component, entries, refFor)
		}

		for pid, entries := range slsByPID {
			if !isAudioStreamType(entries[0].StreamType) {
				continue
			}
			if _, present := pmtAudio[pid]; present {
				continue
			}
			var languages []string
			for _, entry := range entries {
				if entry.Language != "" {
					languages = append(languages, entry.Language)
				}
			}
			b.add("audio_component_missing_in_pmt",
				fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x", channel.ProgramNumber, channel.Major, channel.Minor, pid),
				SeverityError,
				fmt.Sprintf("VCT SLS audio PID 0x%04x has no matching elementary stream in PMT program %d",
					pid, pmt.Extension),
				[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid},
				languages, []TableRef{refFor(item.Group), refFor(pmt)})
		}

		for _, entries := range slsByPID {
			for _, entry := range entries {
				if entry.Language != "" && !validLanguageCode(entry.Language) {
					b.add("invalid_language_code", fmt.Sprintf("vct/program=%d/pid=0x%04x/lang=%s", channel.ProgramNumber, entry.PID, entry.Language),
						SeverityWarning,
						fmt.Sprintf("VCT SLS language %q on PID 0x%04x is not a three-letter ISO 639-2 code",
							entry.Language, entry.PID),
						[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{entry.PID},
						[]string{entry.Language}, []TableRef{refFor(item.Group)})
				}
			}
		}
	}
}

func serviceLocationEntryCount(locations []serviceLocation) int {
	count := 0
	for _, location := range locations {
		count += len(location.Entries)
	}
	return count
}

func compareAudioComponent(b *conflictBuilder, item channelInstance, pmt *tableGroup, sourceID uint16,
	pid uint16, pmtComponent audioComponent, slsEntries []serviceLocationEntry,
	refFor func(*tableGroup) TableRef) {
	channel := item.Channel
	if slsEntries[0].StreamType != pmtComponent.StreamType {
		b.add("stream_type_mismatch",
			fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x", channel.ProgramNumber, channel.Major, channel.Minor, pid),
			SeverityError,
			fmt.Sprintf("stream_type for PID 0x%04x is 0x%02x in VCT SLS but 0x%02x in PMT",
				pid, slsEntries[0].StreamType, pmtComponent.StreamType),
			[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid}, nil,
			[]TableRef{refFor(item.Group), refFor(pmt)})
	}

	var slsLanguages []string
	var duplicateConflict bool
	for _, entry := range slsEntries {
		if entry.Language == "" {
			continue
		}
		slsLanguages = append(slsLanguages, entry.Language)
	}
	slsLanguages = uniqueStrings(slsLanguages)
	if len(slsLanguages) > 1 {
		duplicateConflict = true
		b.add("ambiguous_sls_language",
			fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x", channel.ProgramNumber, channel.Major, channel.Minor, pid),
			SeverityError,
			fmt.Sprintf("VCT SLS declares multiple languages for PID 0x%04x: %s",
				pid, strings.Join(slsLanguages, ", ")),
			[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid}, slsLanguages,
			[]TableRef{refFor(item.Group), refFor(pmt)})
	}

	for _, language := range pmtComponent.Languages {
		if !validLanguageCode(language) {
			b.add("invalid_language_code", fmt.Sprintf("pmt/program=%d/pid=0x%04x/lang=%s", pmt.Extension, pid, language),
				SeverityWarning,
				fmt.Sprintf("PMT language %q on PID 0x%04x is not a three-letter ISO 639-2 code",
					language, pid),
				[]uint16{pmt.Extension}, nil, []uint16{pid}, []string{language},
				[]TableRef{refFor(pmt)})
		}
	}
	if len(pmtComponent.Languages) > 1 {
		b.add("ambiguous_pmt_language", fmt.Sprintf("program=%d/pid=0x%04x", pmt.Extension, pid),
			SeverityWarning,
			fmt.Sprintf("PMT declares multiple primary languages for PID 0x%04x: %s",
				pid, strings.Join(pmtComponent.Languages, ", ")),
			[]uint16{pmt.Extension}, nil, []uint16{pid}, pmtComponent.Languages,
			[]TableRef{refFor(pmt)})
	}
	if duplicateConflict {
		return
	}

	switch {
	case len(slsLanguages) == 0 && len(pmtComponent.Languages) == 0:
		return
	case len(slsLanguages) == 0:
		b.add("audio_language_missing_in_psip",
			fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x", channel.ProgramNumber, channel.Major, channel.Minor, pid),
			SeverityError,
			fmt.Sprintf("PMT language for PID 0x%04x is %s, but the VCT SLS language is unspecified",
				pid, strings.Join(pmtComponent.Languages, ", ")),
			[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid},
			pmtComponent.Languages, []TableRef{refFor(item.Group), refFor(pmt)})
	case len(pmtComponent.Languages) == 0:
		b.add("audio_language_missing_in_pmt",
			fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x", channel.ProgramNumber, channel.Major, channel.Minor, pid),
			SeverityError,
			fmt.Sprintf("VCT SLS language for PID 0x%04x is %s, but the PMT has no language descriptor",
				pid, strings.Join(slsLanguages, ", ")),
			[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid},
			slsLanguages, []TableRef{refFor(item.Group), refFor(pmt)})
	default:
		matched := false
		for _, slsLanguage := range slsLanguages {
			for _, pmtLanguage := range pmtComponent.Languages {
				if slsLanguage == pmtLanguage {
					matched = true
				}
			}
		}
		if !matched {
			b.add("audio_language_mismatch",
				fmt.Sprintf("program=%d/channel=%d.%d/pid=0x%04x/sls=%s/pmt=%s",
					channel.ProgramNumber, channel.Major, channel.Minor, pid,
					strings.Join(slsLanguages, ","), strings.Join(pmtComponent.Languages, ",")),
				SeverityError,
				fmt.Sprintf("audio PID 0x%04x declares language %s in VCT SLS but %s in PMT",
					pid, strings.Join(slsLanguages, ", "), strings.Join(pmtComponent.Languages, ", ")),
				[]uint16{channel.ProgramNumber}, []uint16{sourceID}, []uint16{pid},
				append(slsLanguages, pmtComponent.Languages...), []TableRef{refFor(item.Group), refFor(pmt)})
		}
	}
}

func primaryLanguages(refs []languageRef) []string {
	var languages []string
	for _, ref := range refs {
		switch ref.Role {
		case "iso639", "ac3-primary", "eac3-primary":
			languages = append(languages, ref.Code)
		}
	}
	sort.Strings(languages)
	return uniqueStrings(languages)
}

func validLanguageCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, char := range code {
		if char < 'a' || char > 'z' {
			return false
		}
	}
	return true
}

func pmtPCRPID(group *tableGroup) (uint16, bool) {
	for number := uint8(0); number <= group.LastSection; number++ {
		section := group.Sections[number]
		if section != nil && section.PMT != nil {
			return section.PMT.PCRPID, true
		}
	}
	return 0, false
}
