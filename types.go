package psipmap

import "fmt"

// TableKind identifies one of the ATSC/MPEG tables used by the analyzer.
type TableKind string

const (
	TablePAT  TableKind = "PAT"
	TablePMT  TableKind = "PMT"
	TableTVCT TableKind = "TVCT"
	TableCVCT TableKind = "CVCT"
)

// TableStatus describes how a table version relates to the observed timeline.
type TableStatus string

const (
	StatusCurrent    TableStatus = "current"
	StatusSuperseded TableStatus = "superseded"
	StatusNext       TableStatus = "next"
	StatusIncomplete TableStatus = "incomplete"
)

// TableRef is a compact, JSON-friendly description of a table instance.
type TableRef struct {
	ID            string      `json:"id"`
	Kind          TableKind   `json:"kind"`
	PID           uint16      `json:"pid"`
	TableID       uint8       `json:"tableId"`
	Extension     uint16      `json:"extension"`
	Version       uint8       `json:"version"`
	CurrentNext   bool        `json:"currentNext"`
	Status        TableStatus `json:"status"`
	Complete      bool        `json:"complete"`
	Sections      string      `json:"sections"`
	FirstPacket   uint64      `json:"firstPacket"`
	LastPacket    uint64      `json:"lastPacket"`
	Repeats       int         `json:"repeats"`
	SupersededBy  string      `json:"supersededBy,omitempty"`
	StaleRepeated bool        `json:"staleRepeated,omitempty"`
}

// ChannelRef is the PSIP side of a program/source relationship.
type ChannelRef struct {
	Table       string      `json:"table"`
	TransportID uint16      `json:"transportStreamId"`
	ChannelTSID uint16      `json:"channelTSID"`
	Major       uint16      `json:"major"`
	Minor       uint16      `json:"minor"`
	Program     uint16      `json:"programNumber"`
	SourceID    uint16      `json:"sourceId"`
	ServiceType uint8       `json:"serviceType"`
	ShortName   string      `json:"shortName"`
	Status      TableStatus `json:"status"`
}

// PATRoute is a program-to-PMT-PID route from a PAT.
type PATRoute struct {
	Table   string      `json:"table"`
	PID     uint16      `json:"pid"`
	Program uint16      `json:"programNumber"`
	Status  TableStatus `json:"status"`
}

// PMTRef records that a PMT section declared a program number.
type PMTRef struct {
	Table   string      `json:"table"`
	PID     uint16      `json:"pid"`
	Program uint16      `json:"programNumber"`
	Status  TableStatus `json:"status"`
}

// ProgramNode joins all observations of one MPEG program number.
type ProgramNode struct {
	Number   uint16       `json:"number"`
	Channels []ChannelRef `json:"psipChannels,omitempty"`
	Routes   []PATRoute   `json:"patRoutes,omitempty"`
	PMTs     []PMTRef     `json:"pmts,omitempty"`
}

// SourceNode joins all PSIP channels that use one source_id.
type SourceNode struct {
	ID       uint16       `json:"id"`
	Programs []uint16     `json:"programNumbers"`
	Channels []ChannelRef `json:"psipChannels"`
}

// AudioReference is one audio-component language declaration. Origin tells
// whether it came from the VCT service_location_descriptor or the PMT ES loop.
type AudioReference struct {
	Origin       TableKind   `json:"origin"`
	Table        string      `json:"table"`
	Program      uint16      `json:"programNumber"`
	SourceID     *uint16     `json:"sourceId,omitempty"`
	PID          uint16      `json:"pid"`
	StreamType   uint8       `json:"streamType"`
	Language     string      `json:"language"`
	LanguageRole string      `json:"languageRole,omitempty"`
	Descriptor   uint8       `json:"descriptorTag,omitempty"`
	AudioType    *uint8      `json:"audioType,omitempty"`
	Status       TableStatus `json:"status"`
}

// Edge is one directed edge in the reference graph.
type Edge struct {
	From     string      `json:"from"`
	To       string      `json:"to"`
	Relation string      `json:"relation"`
	Origin   TableKind   `json:"origin"`
	Table    string      `json:"table"`
	Status   TableStatus `json:"status"`
}

// Graph is the current graph plus provenance on every edge.
type Graph struct {
	Programs []ProgramNode    `json:"programs"`
	Sources  []SourceNode     `json:"sources"`
	Audio    []AudioReference `json:"audioReferences"`
	Edges    []Edge           `json:"edges"`
}

// Severity is used to distinguish hard mapping errors from advisory findings.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Conflict identifies an ambiguous or inconsistent mapping.
type Conflict struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Severity  Severity   `json:"severity"`
	Message   string     `json:"message"`
	Programs  []uint16   `json:"programNumbers,omitempty"`
	SourceIDs []uint16   `json:"sourceIds,omitempty"`
	PIDs      []uint16   `json:"pids,omitempty"`
	Languages []string   `json:"languages,omitempty"`
	Tables    []TableRef `json:"tables,omitempty"`
}

// Transition records an observed old table and the table version that replaced
// it. Changes is a human-readable summary of the differing table content.
type Transition struct {
	Key     string   `json:"key"`
	Old     TableRef `json:"old"`
	New     TableRef `json:"new"`
	Changes []string `json:"changes,omitempty"`
	Stale   bool     `json:"stale,omitempty"`
}

// Diagnostic describes malformed input or an unexpected capture condition.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Packet   uint64   `json:"packet,omitempty"`
	PID      uint16   `json:"pid,omitempty"`
}

// Report is the complete result of Analyze.
type Report struct {
	Packets           int          `json:"packets"`
	TransportStreamID uint16       `json:"transportStreamId"`
	Tables            []TableRef   `json:"tables"`
	Graph             Graph        `json:"graph"`
	Conflicts         []Conflict   `json:"conflicts"`
	Transitions       []Transition `json:"transitions"`
	Diagnostics       []Diagnostic `json:"diagnostics,omitempty"`
}

// Options controls capture parsing and analysis.
type Options struct {
	// IgnoreCRC accepts sections with an invalid CRC. It should only be used
	// for synthetic captures or damaged recordings.
	IgnoreCRC bool
}

func tableRefID(kind TableKind, pid uint16, extension uint16, version uint8) string {
	switch kind {
	case TablePAT:
		return fmt.Sprintf("PAT:tsid=0x%04x:v=%d", extension, version)
	case TablePMT:
		return fmt.Sprintf("PMT:pid=0x%04x:program=0x%04x:v=%d", pid, extension, version)
	default:
		return fmt.Sprintf("%s:tsid=0x%04x:v=%d", kind, extension, version)
	}
}
