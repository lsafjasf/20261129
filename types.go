package av1

import (
	"crypto/sha256"
	"encoding/hex"
)

// FrameType is the AV1 frame_type syntax element.
type FrameType uint8

const (
	FrameKey       FrameType = 0
	FrameInter     FrameType = 1
	FrameIntraOnly FrameType = 2
	FrameSwitch    FrameType = 3
)

const (
	IssueInvalidSequenceHeader = "invalid_sequence_header"
	IssueMissingSequenceHeader = "missing_sequence_header"
	IssueInvalidFrameHeader    = "invalid_frame_header"
	IssueMissingReference      = "missing_reference"
	IssueConfigWithoutKeyFrame = "config_without_key_frame"
	IssueResolutionWithoutKey  = "resolution_without_key_frame"
	IssueMissingKeyFrame       = "missing_key_frame"
)

func (t FrameType) String() string {
	switch t {
	case FrameKey:
		return "key"
	case FrameInter:
		return "inter"
	case FrameIntraOnly:
		return "intra_only"
	case FrameSwitch:
		return "switch"
	default:
		return "unknown"
	}
}

// ParameterSet is one sequence-header generation. Frames must be interpreted
// with the generation active when their temporal unit reaches them.
type ParameterSet struct {
	Generation uint64 `json:"generation"`
	Hash       string `json:"hash"`
	MaxWidth   int    `json:"maxWidth"`
	MaxHeight  int    `json:"maxHeight"`
	Data       []byte `json:"data,omitempty"`
}

// FrameInfo reports the size and sequence-header generation that a frame
// header requires. Valid is false when the frame cannot legally start with the
// currently active configuration (for example, a resolution change without a
// key frame).
type FrameInfo struct {
	TemporalUnit      int       `json:"temporalUnit"`
	Index             int       `json:"index"`
	FrameType         FrameType `json:"frameType"`
	KeyFrame          bool      `json:"keyFrame"`
	ShowFrame         bool      `json:"showFrame"`
	ShowExistingFrame bool      `json:"showExistingFrame"`
	Width             int       `json:"width"`
	Height            int       `json:"height"`
	CodedWidth        int       `json:"codedWidth"`
	RenderWidth       int       `json:"renderWidth"`
	RenderHeight      int       `json:"renderHeight"`
	ConfigGeneration  uint64    `json:"configGeneration"`
	ParameterSetHash  string    `json:"parameterSetHash"`
	TemporalID        uint8     `json:"temporalId"`
	SpatialID         uint8     `json:"spatialId"`
	Valid             bool      `json:"valid"`
}

// Transition records a configuration-generation or resolution change.
type Transition struct {
	TemporalUnit   int    `json:"temporalUnit"`
	FrameIndex     int    `json:"frameIndex"`
	FromGeneration uint64 `json:"fromGeneration"`
	ToGeneration   uint64 `json:"toGeneration"`
	FromWidth      int    `json:"fromWidth"`
	FromHeight     int    `json:"fromHeight"`
	ToWidth        int    `json:"toWidth"`
	ToHeight       int    `json:"toHeight"`
	KeyFrame       bool   `json:"keyFrame"`
	Legal          bool   `json:"legal"`
	Reason         string `json:"reason"`
}

// Issue describes a condition that prevents the frame stream from being
// decoded deterministically.
type Issue struct {
	TemporalUnit     int    `json:"temporalUnit"`
	FrameIndex       int    `json:"frameIndex"`
	ConfigGeneration uint64 `json:"configGeneration"`
	Kind             string `json:"kind"`
	Message          string `json:"message"`
}

// Report contains all sequence-header generations and parsed frame headers in
// bitstream order.
type Report struct {
	ParameterSets []ParameterSet `json:"parameterSets"`
	Frames        []FrameInfo    `json:"frames"`
	Transitions   []Transition   `json:"transitions"`
	Issues        []Issue        `json:"issues"`
}

// Valid reports whether every parsed frame can use its reported configuration.
func (r *Report) Valid() bool {
	return len(r.Issues) == 0
}

func sequenceHash(payload []byte) string {
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// OBUType is the AV1 open bitstream unit type.
type OBUType uint8

const (
	OBUSequenceHeader       OBUType = 1
	OBUTemporalDelimiter    OBUType = 2
	OBUFrameHeader          OBUType = 3
	OBUTileGroup            OBUType = 4
	OBUMetadata             OBUType = 5
	OBUFrame                OBUType = 6
	OBURedundantFrameHeader OBUType = 7
	OBUTileList             OBUType = 8
	OBUPadding              OBUType = 15
)

// OBU is one parsed low-overhead AV1 OBU.
type OBU struct {
	Type       OBUType
	TemporalID uint8
	SpatialID  uint8
	Payload    []byte
	Offset     int
}

// TemporalUnit groups OBUs that belong to one temporal unit.
type TemporalUnit struct {
	Index int
	OBUs  []OBU
}
