package psipmap

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// WriteJSON writes the complete structured report.
func WriteJSON(w io.Writer, report *Report) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

// WriteText writes a human-readable graph and conflict report.
func WriteText(w io.Writer, report *Report) error {
	if _, err := fmt.Fprintf(w, "ATSC PSIP/PAT/PMT reference audit\n"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "packets=%d transport_stream_id=0x%04x tables=%d conflicts=%d\n",
		report.Packets, report.TransportStreamID, len(report.Tables), len(report.Conflicts)); err != nil {
		return err
	}
	writeTables(w, report.Tables)
	writePrograms(w, report.Graph)
	writeSources(w, report.Graph)
	writeAudio(w, report.Graph)
	writeEdges(w, report.Graph.Edges)
	writeConflicts(w, report.Conflicts)
	writeTransitions(w, report.Transitions)
	writeDiagnostics(w, report.Diagnostics)
	return nil
}

func writeTables(w io.Writer, refs []TableRef) {
	fmt.Fprintln(w, "\nTables:")
	if len(refs) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, ref := range refs {
		stale := ""
		if ref.StaleRepeated {
			stale = " stale_repeated"
		}
		fmt.Fprintf(w, "  [%-10s] %-4s pid=0x%04x ext=0x%04x v=%d current_next=%t sections=%s packets=%d-%d repeats=%d%s\n",
			ref.Status, ref.Kind, ref.PID, ref.Extension, ref.Version, ref.CurrentNext,
			ref.Sections, ref.FirstPacket, ref.LastPacket, ref.Repeats, stale)
	}
}

func writePrograms(w io.Writer, graph Graph) {
	fmt.Fprintln(w, "\nPrograms:")
	if len(graph.Programs) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, program := range graph.Programs {
		fmt.Fprintf(w, "  program %d\n", program.Number)
		for _, channel := range program.Channels {
			fmt.Fprintf(w, "    PSIP %d.%d name=%q source=%d service_type=0x%02x [%s]\n",
				channel.Major, channel.Minor, channel.ShortName, channel.SourceID,
				channel.ServiceType, channel.Status)
		}
		for _, route := range program.Routes {
			fmt.Fprintf(w, "    PAT -> PMT pid=0x%04x [%s]\n", route.PID, route.Status)
		}
		for _, pmt := range program.PMTs {
			fmt.Fprintf(w, "    PMT pid=0x%04x declares program %d [%s]\n",
				pmt.PID, pmt.Program, pmt.Status)
		}
	}
}

func writeSources(w io.Writer, graph Graph) {
	fmt.Fprintln(w, "\nSources:")
	if len(graph.Sources) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, source := range graph.Sources {
		fmt.Fprintf(w, "  source_id %d -> programs %s\n",
			source.ID, uint16List(source.Programs))
		for _, channel := range source.Channels {
			fmt.Fprintf(w, "    channel %d.%d program=%d name=%q\n",
				channel.Major, channel.Minor, channel.Program, channel.ShortName)
		}
	}
}

func writeAudio(w io.Writer, graph Graph) {
	fmt.Fprintln(w, "\nAudio language references:")
	if len(graph.Audio) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	refs := append([]AudioReference(nil), graph.Audio...)
	sort.SliceStable(refs, func(i, j int) bool {
		if refs[i].Program != refs[j].Program {
			return refs[i].Program < refs[j].Program
		}
		if refs[i].PID != refs[j].PID {
			return refs[i].PID < refs[j].PID
		}
		if refs[i].Origin != refs[j].Origin {
			return refs[i].Origin < refs[j].Origin
		}
		return refs[i].Language < refs[j].Language
	})
	for _, ref := range refs {
		source := ""
		if ref.SourceID != nil {
			source = fmt.Sprintf(" source=%d", *ref.SourceID)
		}
		role := ""
		if ref.LanguageRole != "" {
			role = " role=" + ref.LanguageRole
		}
		fmt.Fprintf(w, "  %-4s program=%d%s pid=0x%04x type=0x%02x lang=%s%s [%s]\n",
			ref.Origin, ref.Program, source, ref.PID, ref.StreamType,
			displayLanguage(ref.Language), role, ref.Status)
	}
}

func writeEdges(w io.Writer, edges []Edge) {
	fmt.Fprintln(w, "\nEdges:")
	if len(edges) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, edge := range edges {
		fmt.Fprintf(w, "  %-20s -[%s]-> %-20s [%s %s]\n",
			edge.From, edge.Relation, edge.To, edge.Origin, edge.Status)
	}
}

func writeConflicts(w io.Writer, conflicts []Conflict) {
	errors, warnings := conflictCounts(conflicts)
	fmt.Fprintf(w, "\nConflicts: %d error(s), %d warning(s)\n", errors, warnings)
	if len(conflicts) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, conflict := range conflicts {
		fmt.Fprintf(w, "  [%s] %s: %s\n", conflict.Severity, conflict.Kind, conflict.Message)
		if len(conflict.Programs) > 0 {
			fmt.Fprintf(w, "    programs=%s", uint16List(conflict.Programs))
		}
		if len(conflict.SourceIDs) > 0 {
			fmt.Fprintf(w, " source_ids=%s", uint16List(conflict.SourceIDs))
		}
		if len(conflict.PIDs) > 0 {
			fmt.Fprintf(w, " pids=%s", pidList(conflict.PIDs))
		}
		if len(conflict.Languages) > 0 {
			fmt.Fprintf(w, " languages=%s", strings.Join(conflict.Languages, ","))
		}
		if len(conflict.Programs)+len(conflict.SourceIDs)+len(conflict.PIDs)+len(conflict.Languages) > 0 {
			fmt.Fprintln(w)
		}
		for _, table := range conflict.Tables {
			fmt.Fprintf(w, "    table %s [%s]\n", table.ID, table.Status)
		}
	}
}

func writeTransitions(w io.Writer, transitions []Transition) {
	fmt.Fprintln(w, "\nTable transitions (old -> updated):")
	if len(transitions) == 0 {
		fmt.Fprintln(w, "  none")
		return
	}
	for _, transition := range transitions {
		fmt.Fprintf(w, "  %s: %s v%d [packets %d-%d] -> %s v%d [packets %d-%d]",
			transition.Key, transition.Old.Kind, transition.Old.Version,
			transition.Old.FirstPacket, transition.Old.LastPacket,
			transition.New.Kind, transition.New.Version,
			transition.New.FirstPacket, transition.New.LastPacket)
		if transition.Stale {
			fmt.Fprint(w, " (old repeated after update)")
		}
		fmt.Fprintln(w)
		for _, change := range transition.Changes {
			fmt.Fprintf(w, "    %s\n", change)
		}
	}
}

func writeDiagnostics(w io.Writer, diagnostics []Diagnostic) {
	if len(diagnostics) == 0 {
		return
	}
	fmt.Fprintln(w, "\nDiagnostics:")
	for _, diagnostic := range diagnostics {
		fmt.Fprintf(w, "  [%s] %s", diagnostic.Severity, diagnostic.Message)
		if diagnostic.Packet != 0 {
			fmt.Fprintf(w, " (packet %d", diagnostic.Packet)
			if diagnostic.PID != 0 {
				fmt.Fprintf(w, ", pid 0x%04x", diagnostic.PID)
			}
			fmt.Fprint(w, ")")
		}
		fmt.Fprintln(w)
	}
}

func conflictCounts(conflicts []Conflict) (errors, warnings int) {
	for _, conflict := range conflicts {
		if conflict.Severity == SeverityError {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

func pidList(values []uint16) string {
	parts := make([]string, 0, len(values))
	for _, value := range uniqueUint16(values) {
		parts = append(parts, fmt.Sprintf("0x%04x", value))
	}
	return strings.Join(parts, ",")
}
