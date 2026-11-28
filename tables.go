package psipmap

import (
	"fmt"
	"sort"
	"strings"
)

type parsedSection struct {
	Raw    rawSection
	Header sectionHeader
	Kind   TableKind
	PAT    *patSection
	PMT    *pmtSection
	VCT    *vctSection
}

type tableGroup struct {
	Kind        TableKind
	PID         uint16
	TableID     uint8
	Extension   uint16
	Version     uint8
	CurrentNext bool
	FirstPacket uint64
	LastPacket  uint64
	Repeats     int
	Sections    map[uint8]*parsedSection
	LastSection uint8
}

func (g *tableGroup) identity() string {
	switch g.Kind {
	case TablePAT:
		return fmt.Sprintf("PAT/tsid=0x%04x", g.Extension)
	case TablePMT:
		return fmt.Sprintf("PMT/pid=0x%04x", g.PID)
	default:
		return fmt.Sprintf("%s/tsid=0x%04x", g.Kind, g.Extension)
	}
}

func (g *tableGroup) key() string {
	return fmt.Sprintf("%s/tid=0x%02x/ext=0x%04x/v=%d/current=%t",
		g.identity(), g.TableID, g.Extension, g.Version, g.CurrentNext)
}

func (g *tableGroup) complete() bool {
	if len(g.Sections) == 0 {
		return false
	}
	for number := uint8(0); number <= g.LastSection; number++ {
		if g.Sections[number] == nil {
			return false
		}
	}
	return true
}

func (g *tableGroup) updateBounds(section *parsedSection) {
	if section.Raw.FirstPacket < g.FirstPacket {
		g.FirstPacket = section.Raw.FirstPacket
	}
	if section.Raw.LastPacket > g.LastPacket {
		g.LastPacket = section.Raw.LastPacket
	}
	g.Repeats += section.Raw.Repeats
}

func (g *tableGroup) sectionText() string {
	numbers := make([]int, 0, len(g.Sections))
	for number := range g.Sections {
		numbers = append(numbers, int(number))
	}
	sort.Ints(numbers)
	parts := make([]string, 0, len(numbers))
	for _, number := range numbers {
		parts = append(parts, fmt.Sprint(number))
	}
	return fmt.Sprintf("%s/%d", strings.Join(parts, ","), g.LastSection)
}

func (g *tableGroup) tableRef(status TableStatus, supersededBy string) TableRef {
	return TableRef{
		ID:           tableRefID(g.Kind, g.PID, g.Extension, g.Version),
		Kind:         g.Kind,
		PID:          g.PID,
		TableID:      g.TableID,
		Extension:    g.Extension,
		Version:      g.Version,
		CurrentNext:  g.CurrentNext,
		Status:       status,
		Complete:     g.complete(),
		Sections:     g.sectionText(),
		FirstPacket:  g.FirstPacket,
		LastPacket:   g.LastPacket,
		Repeats:      g.Repeats,
		SupersededBy: supersededBy,
	}
}

type tableSelection struct {
	Groups      []*tableGroup
	Refs        []TableRef
	Current     map[string]*tableGroup
	Transitions []Transition
}

func parseRawSections(raw []rawSection, opts Options) ([]*parsedSection, []Diagnostic) {
	var parsed []*parsedSection
	var diagnostics []Diagnostic
	for _, item := range raw {
		if crc32MPEG(item.Data) != 0 {
			if !opts.IgnoreCRC {
				diagnostics = append(diagnostics, Diagnostic{
					Severity: SeverityError,
					Message:  fmt.Sprintf("CRC-32 mismatch on PID 0x%04x table_id 0x%02x", item.PID, item.Data[0]),
					Packet:   item.FirstPacket,
					PID:      item.PID,
				})
				continue
			}
			diagnostics = append(diagnostics, Diagnostic{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("CRC-32 mismatch accepted on PID 0x%04x", item.PID),
				Packet:   item.FirstPacket,
				PID:      item.PID,
			})
		}
		header, err := parseSectionHeader(item.Data)
		if err != nil {
			diagnostics = append(diagnostics, Diagnostic{
				Severity: SeverityError,
				Message:  fmt.Sprintf("PID 0x%04x section rejected: %v", item.PID, err),
				Packet:   item.FirstPacket,
				PID:      item.PID,
			})
			continue
		}
		section := &parsedSection{Raw: item, Header: header}
		switch header.TableID {
		case 0x00:
			if item.PID != 0 {
				diagnostics = append(diagnostics, Diagnostic{
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("PAT found on non-zero PID 0x%04x; ignored", item.PID),
					Packet:   item.FirstPacket,
					PID:      item.PID,
				})
				continue
			}
			section.Kind = TablePAT
			section.PAT, err = parsePAT(header)
		case 0x02:
			section.Kind = TablePMT
			section.PMT, err = parsePMT(header)
		case 0xC8:
			section.Kind = TableTVCT
			section.VCT, err = parseVCT(header)
		case 0xC9:
			section.Kind = TableCVCT
			section.VCT, err = parseVCT(header)
		}
		if err != nil {
			diagnostics = append(diagnostics, Diagnostic{
				Severity: SeverityError,
				Message:  fmt.Sprintf("PID 0x%04x table_id 0x%02x rejected: %v", item.PID, header.TableID, err),
				Packet:   item.FirstPacket,
				PID:      item.PID,
			})
			continue
		}
		if section.Kind == TableTVCT || section.Kind == TableCVCT {
			if item.PID != psipBasePID {
				diagnostics = append(diagnostics, Diagnostic{
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("%s on non-base PID 0x%04x", section.Kind, item.PID),
					Packet:   item.FirstPacket,
					PID:      item.PID,
				})
			}
		}
		parsed = append(parsed, section)
	}
	return parsed, diagnostics
}

func groupSections(parsed []*parsedSection) []*tableGroup {
	groups := make(map[string]*tableGroup)
	for _, section := range parsed {
		groupKey := fmt.Sprintf("%s/tid=0x%02x/ext=0x%04x/v=%d/current=%t",
			tableIdentity(section.Kind, section.Raw.PID, section.Header.Extension),
			section.Header.TableID, section.Header.Extension, section.Header.Version, section.Header.CurrentNext)
		group := groups[groupKey]
		if group == nil {
			group = &tableGroup{
				Kind:        section.Kind,
				PID:         section.Raw.PID,
				TableID:     section.Header.TableID,
				Extension:   section.Header.Extension,
				Version:     section.Header.Version,
				CurrentNext: section.Header.CurrentNext,
				FirstPacket: section.Raw.FirstPacket,
				LastPacket:  section.Raw.LastPacket,
				Sections:    make(map[uint8]*parsedSection),
			}
			groups[groupKey] = group
		}
		if section.Header.LastSection > group.LastSection {
			group.LastSection = section.Header.LastSection
		}
		group.Sections[section.Header.SectionNumber] = section
		group.updateBounds(section)
	}

	order := make([]*tableGroup, 0, len(groups))
	for _, group := range groups {
		order = append(order, group)
	}
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].FirstPacket != order[j].FirstPacket {
			return order[i].FirstPacket < order[j].FirstPacket
		}
		if order[i].Version != order[j].Version {
			return order[i].Version < order[j].Version
		}
		return order[i].key() < order[j].key()
	})
	return order
}

func tableIdentity(kind TableKind, pid uint16, extension uint16) string {
	switch kind {
	case TablePAT:
		return fmt.Sprintf("PAT/tsid=0x%04x", extension)
	case TablePMT:
		return fmt.Sprintf("PMT/pid=0x%04x", pid)
	default:
		return fmt.Sprintf("%s/tsid=0x%04x", kind, extension)
	}
}

func selectTables(groups []*tableGroup) tableSelection {
	byIdentity := make(map[string][]*tableGroup)
	for _, group := range groups {
		byIdentity[group.identity()] = append(byIdentity[group.identity()], group)
	}

	selection := tableSelection{Current: make(map[string]*tableGroup)}
	identities := make([]string, 0, len(byIdentity))
	for identity := range byIdentity {
		identities = append(identities, identity)
	}
	sort.Strings(identities)

	for _, identity := range identities {
		items := byIdentity[identity]
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].FirstPacket != items[j].FirstPacket {
				return items[i].FirstPacket < items[j].FirstPacket
			}
			return items[i].Version < items[j].Version
		})

		var latestComplete *tableGroup
		for _, group := range items {
			if group.CurrentNext && group.complete() {
				if latestComplete == nil || isNewerTableVersion(group, latestComplete) {
					latestComplete = group
				}
			}
		}
		if latestComplete != nil {
			selection.Current[identity] = latestComplete
		}

		statuses := make(map[*tableGroup]TableStatus)
		for _, group := range items {
			switch {
			case !group.complete():
				statuses[group] = StatusIncomplete
			case !group.CurrentNext:
				statuses[group] = StatusNext
			case group == latestComplete:
				statuses[group] = StatusCurrent
			default:
				statuses[group] = StatusSuperseded
			}
		}
		for _, group := range items {
			ref := group.tableRef(statuses[group], "")
			if latestComplete != nil && group != latestComplete && statuses[group] != StatusNext &&
				group.LastPacket > latestComplete.FirstPacket {
				ref.StaleRepeated = true
			}
			if statuses[group] == StatusSuperseded && latestComplete != nil {
				ref.SupersededBy = tableRefID(latestComplete.Kind, latestComplete.PID, latestComplete.Extension, latestComplete.Version)
			}
			selection.Refs = append(selection.Refs, ref)
		}

		var timeline []*tableGroup
		for _, group := range items {
			if !group.CurrentNext || !group.complete() {
				continue
			}
			if latestComplete != nil && (group == latestComplete || group.FirstPacket <= latestComplete.FirstPacket) {
				timeline = append(timeline, group)
			}
		}
		for index := 0; index+1 < len(timeline); index++ {
			oldGroup := timeline[index]
			newGroup := timeline[index+1]
			oldStatus := StatusSuperseded
			if oldGroup == latestComplete {
				oldStatus = StatusCurrent
			}
			newStatus := StatusSuperseded
			if newGroup == latestComplete {
				newStatus = StatusCurrent
			}
			oldRef := oldGroup.tableRef(oldStatus, "")
			newRef := newGroup.tableRef(newStatus, "")
			stale := oldGroup.LastPacket > newGroup.FirstPacket
			oldRef.StaleRepeated = stale
			selection.Transitions = append(selection.Transitions, Transition{
				Key:     identity,
				Old:     oldRef,
				New:     newRef,
				Changes: diffTableContent(oldGroup, newGroup),
				Stale:   stale,
			})
		}
	}
	selection.Groups = groups
	sort.SliceStable(selection.Refs, func(i, j int) bool {
		if selection.Refs[i].FirstPacket != selection.Refs[j].FirstPacket {
			return selection.Refs[i].FirstPacket < selection.Refs[j].FirstPacket
		}
		return selection.Refs[i].ID < selection.Refs[j].ID
	})
	return selection
}

func isNewerTableVersion(candidate, current *tableGroup) bool {
	if candidate.Kind == TablePMT && candidate.Extension != current.Extension {
		return candidate.FirstPacket > current.FirstPacket
	}
	delta := (int(candidate.Version) - int(current.Version) + 32) % 32
	return delta >= 1 && delta <= 16
}

func diffTableContent(oldGroup, newGroup *tableGroup) []string {
	oldLines := tableContentLines(oldGroup)
	newLines := tableContentLines(newGroup)
	oldSet := make(map[string]bool, len(oldLines))
	newSet := make(map[string]bool, len(newLines))
	for _, line := range oldLines {
		oldSet[line] = true
	}
	for _, line := range newLines {
		newSet[line] = true
	}
	var changes []string
	for _, line := range oldLines {
		if !newSet[line] {
			changes = append(changes, "old: "+line)
		}
	}
	for _, line := range newLines {
		if !oldSet[line] {
			changes = append(changes, "new: "+line)
		}
	}
	return changes
}
