package av1prefix

// NetworkSlice is one transport payload. Slices are assembled in slice order;
// an OBU may span any number of slices.
type NetworkSlice struct {
	ID   string
	Data []byte
}

// IssueSeverity distinguishes informational findings from frame-breaking
// errors.
type IssueSeverity string

const (
	SeverityInfo    IssueSeverity = "info"
	SeverityWarning IssueSeverity = "warning"
	SeverityError   IssueSeverity = "error"
)

// IssueKind identifies a recoverability class found while walking the stream.
type IssueKind string

const (
	IssueInvalidHeader      IssueKind = "invalid_header"
	IssueTruncatedOBU       IssueKind = "truncated_obu"
	IssueTruncatedMetadata  IssueKind = "truncated_metadata"
	IssueDuplicateOBU       IssueKind = "duplicate_obu"
	IssueDuplicateTileGroup IssueKind = "duplicate_tile_group"
	IssueOrphanTileGroup    IssueKind = "orphan_tile_group"
	IssueMissingTile        IssueKind = "missing_tile"
	IssueTruncatedTile      IssueKind = "truncated_tile"
	IssueConflictingTile    IssueKind = "conflicting_tile"
	IssueFrameParse         IssueKind = "frame_parse"
	IssueUnsupportedOBU     IssueKind = "unsupported_obu"
)

// Issue is a diagnostic with byte and slice provenance.
type Issue struct {
	Kind          IssueKind
	Severity      IssueSeverity
	Message       string
	Offset        int
	BoundaryIndex int
	OBUID         string
	FrameID       string
	TileID        string
}

// OBURecord is one row of the OBU dependency table.
type OBURecord struct {
	OBU
	FrameID    string
	TileIDs    []string
	DependsOn  []string
	Duplicate  bool
	Dropped    bool
	DropReason string
}

// FrameRecord is one row of the frame dependency table.
type FrameRecord struct {
	ID              string
	Index           int
	TemporalUnit    int
	KeyFrame        bool
	ShowExisting    bool
	Complete        bool
	StartOffset     int
	EndOffset       int
	Width           int
	Height          int
	TileCols        int
	TileRows        int
	OBUIDs          []string
	HeaderOBUIDs    []string
	TileGroupOBUIDs []string
	TileIDs         []string
	DependsOn       []string
	Error           string
	failureOffset   int
}

// TileRecord is one row of the tile dependency table.
type TileRecord struct {
	ID        string
	FrameID   string
	OBUID     string
	Number    int
	Col       int
	Row       int
	Offset    int
	Size      int
	Complete  bool
	Duplicate bool
}

// Break points at the earliest slice boundary that leaves a frame incomplete
// or corrupt. BoundaryIndex is an index into Report.Boundaries.
type Break struct {
	BoundaryIndex int
	Offset        int
	FrameID       string
	OBUID         string
	Reason        string
}

// Report is both the dependency table and the transport diagnosis.
type Report struct {
	TotalBytes int
	Boundaries []int
	SliceIDs   []string
	OBUs       []OBURecord
	Frames     []FrameRecord
	Tiles      []TileRecord
	Issues     []Issue
	FirstBreak *Break
}

// Tables is a convenience view that makes the three dependency levels explicit.
type Tables struct {
	OBUs   []OBURecord
	Frames []FrameRecord
	Tiles  []TileRecord
}

// DependencyTables returns the OBU, frame, and tile rows from the report.
func (r *Report) DependencyTables() Tables {
	if r == nil {
		return Tables{}
	}
	return Tables{OBUs: r.OBUs, Frames: r.Frames, Tiles: r.Tiles}
}

// PlayablePrefix is a byte-exact AV1 OBU prefix that contains only complete
// frames. It is produced without decoding any picture.
type PlayablePrefix struct {
	Data          []byte
	FrameCount    int
	LastFrameID   string
	EndOffset     int
	Report        *Report
	DroppedOBUIDs []string
}
