package psipmap

import (
	"fmt"
	"sort"
)

func buildGraph(state *analysisData) Graph {
	var graph Graph
	programMap := make(map[uint16]*ProgramNode)
	sourceMap := make(map[uint16]*SourceNode)
	edgeMap := make(map[string]bool)
	programSources := make(map[uint16][]uint16)

	program := func(number uint16) *ProgramNode {
		if node := programMap[number]; node != nil {
			return node
		}
		node := &ProgramNode{Number: number}
		programMap[number] = node
		return node
	}
	source := func(id uint16) *SourceNode {
		if node := sourceMap[id]; node != nil {
			return node
		}
		node := &SourceNode{ID: id}
		sourceMap[id] = node
		return node
	}
	addEdge := func(from, to, relation string, origin TableKind, table string) {
		key := fmt.Sprintf("%s|%s|%s|%s|%s", from, to, relation, origin, table)
		if edgeMap[key] {
			return
		}
		edgeMap[key] = true
		graph.Edges = append(graph.Edges, Edge{
			From: from, To: to, Relation: relation, Origin: origin,
			Table: table, Status: StatusCurrent,
		})
	}
	addAudio := func(ref AudioReference) {
		graph.Audio = append(graph.Audio, ref)
		to := audioNodeID(ref.PID, ref.Language)
		switch ref.Origin {
		case TablePMT:
			from := fmt.Sprintf("program:%d", ref.Program)
			addEdge(from, to, "pmt_program_audio", ref.Origin, ref.Table)
			addEdge(fmt.Sprintf("pmtpid:0x%04x", ref.PID), to, "pmt_component", ref.Origin, ref.Table)
		case TableTVCT, TableCVCT:
			addEdge(fmt.Sprintf("program:%d", ref.Program), to, "psip_program_audio", ref.Origin, ref.Table)
			if ref.SourceID != nil {
				addEdge(fmt.Sprintf("source:%d", *ref.SourceID), to, "psip_source_audio", ref.Origin, ref.Table)
			}
		}
	}

	for _, route := range state.PATPrograms {
		if route.Number == 0 || route.PID == 0x1FFB {
			continue
		}
		ref := state.tableRef(state.PrimaryPAT)
		program(route.Number).Routes = append(program(route.Number).Routes, PATRoute{
			Table: ref.ID, PID: route.PID, Program: route.Number, Status: StatusCurrent,
		})
		addEdge(fmt.Sprintf("program:%d", route.Number), fmt.Sprintf("pmtpid:0x%04x", route.PID),
			"pat_routes", TablePAT, ref.ID)
	}

	for _, group := range state.PMTs {
		ref := state.tableRef(group)
		programNumber := group.Extension
		program(programNumber).PMTs = append(program(programNumber).PMTs, PMTRef{
			Table: ref.ID, PID: group.PID, Program: programNumber, Status: StatusCurrent,
		})
		addEdge(fmt.Sprintf("pmtpid:0x%04x", group.PID), fmt.Sprintf("program:%d", programNumber),
			"pmt_declares", TablePMT, ref.ID)
		for _, stream := range pmtStreams(group) {
			if !stream.Audio && len(stream.Languages) == 0 {
				continue
			}
			if len(stream.Languages) == 0 {
				addAudio(AudioReference{
					Origin: TablePMT, Table: ref.ID, Program: programNumber,
					PID: stream.PID, StreamType: stream.StreamType,
					Language: "", Status: StatusCurrent,
				})
				continue
			}
			for _, language := range stream.Languages {
				audioRef := AudioReference{
					Origin: TablePMT, Table: ref.ID, Program: programNumber,
					PID: stream.PID, StreamType: stream.StreamType,
					Language: language.Code, LanguageRole: language.Role,
					Descriptor: language.Descriptor, AudioType: language.AudioType,
					Status: StatusCurrent,
				}
				addAudio(audioRef)
			}
		}
	}

	for _, item := range state.Channels {
		group := item.Group
		channel := item.Channel
		ref := state.tableRef(group)
		channelRef := ChannelRef{
			Table: ref.ID, TransportID: group.Extension,
			ChannelTSID: channel.ChannelTSID, Major: channel.Major, Minor: channel.Minor,
			Program: channel.ProgramNumber, SourceID: channel.SourceID,
			ServiceType: channel.ServiceType, ShortName: channel.ShortName,
			Status: StatusCurrent,
		}
		program(channel.ProgramNumber).Channels =
			append(program(channel.ProgramNumber).Channels, channelRef)
		programNode := source(channel.SourceID)
		programNode.Programs = appendUnique(programNode.Programs, channel.ProgramNumber)
		programNode.Channels = append(programNode.Channels, channelRef)
		programSources[channel.ProgramNumber] =
			appendUnique(programSources[channel.ProgramNumber], channel.SourceID)
		addEdge(fmt.Sprintf("program:%d", channel.ProgramNumber), fmt.Sprintf("source:%d", channel.SourceID),
			"psip_program_source", group.Kind, ref.ID)

		for _, location := range channel.ServiceLocations {
			for _, entry := range location.Entries {
				if !isAudioStreamType(entry.StreamType) && entry.Language == "" {
					continue
				}
				sourceID := channel.SourceID
				addAudio(AudioReference{
					Origin: group.Kind, Table: ref.ID, Program: channel.ProgramNumber,
					SourceID: &sourceID, PID: entry.PID, StreamType: entry.StreamType,
					Language: entry.Language, LanguageRole: "sls", Status: StatusCurrent,
				})
			}
		}
	}

	for _, audioRef := range graph.Audio {
		if audioRef.Origin != TablePMT {
			continue
		}
		for _, sourceID := range programSources[audioRef.Program] {
			addEdge(fmt.Sprintf("source:%d", sourceID), audioNodeID(audioRef.PID, audioRef.Language),
				"source_pmt_audio", TablePMT, audioRef.Table)
		}
	}

	for _, node := range programMap {
		graph.Programs = append(graph.Programs, *node)
	}
	for _, node := range sourceMap {
		graph.Sources = append(graph.Sources, *node)
	}
	sort.Slice(graph.Programs, func(i, j int) bool { return graph.Programs[i].Number < graph.Programs[j].Number })
	sort.Slice(graph.Sources, func(i, j int) bool { return graph.Sources[i].ID < graph.Sources[j].ID })
	sort.SliceStable(graph.Audio, func(i, j int) bool {
		if graph.Audio[i].PID != graph.Audio[j].PID {
			return graph.Audio[i].PID < graph.Audio[j].PID
		}
		if graph.Audio[i].Language != graph.Audio[j].Language {
			return graph.Audio[i].Language < graph.Audio[j].Language
		}
		if graph.Audio[i].Origin != graph.Audio[j].Origin {
			return graph.Audio[i].Origin < graph.Audio[j].Origin
		}
		return graph.Audio[i].Table < graph.Audio[j].Table
	})
	sort.SliceStable(graph.Edges, func(i, j int) bool {
		if graph.Edges[i].From != graph.Edges[j].From {
			return graph.Edges[i].From < graph.Edges[j].From
		}
		if graph.Edges[i].To != graph.Edges[j].To {
			return graph.Edges[i].To < graph.Edges[j].To
		}
		if graph.Edges[i].Relation != graph.Edges[j].Relation {
			return graph.Edges[i].Relation < graph.Edges[j].Relation
		}
		return graph.Edges[i].Table < graph.Edges[j].Table
	})
	return graph
}

func audioNodeID(pid uint16, language string) string {
	if language == "" {
		return fmt.Sprintf("audio:pid=0x%04x:lang=none", pid)
	}
	return fmt.Sprintf("audio:pid=0x%04x:lang=%s", pid, language)
}

func appendUnique(values []uint16, value uint16) []uint16 {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
