package psipmap

import (
	"fmt"
	"sort"
	"strings"
)

func tableContentLines(group *tableGroup) []string {
	var lines []string
	numbers := make([]int, 0, len(group.Sections))
	for number := range group.Sections {
		numbers = append(numbers, int(number))
	}
	sort.Ints(numbers)
	for _, number := range numbers {
		section := group.Sections[uint8(number)]
		switch group.Kind {
		case TablePAT:
			if section.PAT == nil {
				continue
			}
			for _, program := range section.PAT.Programs {
				lines = append(lines, fmt.Sprintf("PAT program=%d pid=0x%04x", program.Number, program.PID))
			}
		case TablePMT:
			if section.PMT == nil {
				continue
			}
			lines = append(lines, fmt.Sprintf("PMT program=%d PCR=0x%04x", section.PMT.ProgramNumber, section.PMT.PCRPID))
			for _, stream := range section.PMT.Streams {
				lines = append(lines, fmt.Sprintf("PMT ES pid=0x%04x type=0x%02x %s",
					stream.PID, stream.StreamType, formatLanguages(stream.Languages)))
			}
		case TableTVCT, TableCVCT:
			if section.VCT == nil {
				continue
			}
			for _, channel := range section.VCT.Channels {
				lines = append(lines, fmt.Sprintf("%s channel=%d.%d program=%d source=%d name=%q",
					group.Kind, channel.Major, channel.Minor, channel.ProgramNumber, channel.SourceID, channel.ShortName))
				for _, location := range channel.ServiceLocations {
					for _, entry := range location.Entries {
						lines = append(lines, fmt.Sprintf("%s SLS pid=0x%04x type=0x%02x lang=%s",
							group.Kind, entry.PID, entry.StreamType, displayLanguage(entry.Language)))
					}
				}
			}
		}
	}
	return lines
}

func formatLanguages(refs []languageRef) string {
	if len(refs) == 0 {
		return "lang=none"
	}
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		parts = append(parts, ref.Code+"/"+ref.Role)
	}
	return "lang=" + strings.Join(parts, ",")
}

func displayLanguage(code string) string {
	if code == "" {
		return "none"
	}
	return code
}
