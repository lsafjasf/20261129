package av1prefix

import (
	"crypto/sha256"
	"fmt"
)

type frameBuild struct {
	record      FrameRecord
	header      *frameHeaderInfo
	headerHash  [32]byte
	groups      []*groupBuild
	groupByHash map[[32]byte]*groupBuild
	coverage    map[int]*TileRecord
	tileHashes  map[int][32]byte
	corrupt     bool
	finished    bool
}

type groupBuild struct {
	obu       *obuSpan
	parsed    parsedTileGroup
	hash      [32]byte
	duplicate bool
	tileIDs   []string
}

type analyzeState struct {
	report       *Report
	sliceEnds    []int
	data         []byte
	seq          *sequenceInfo
	seqOBUID     string
	refs         [numRefFrames]referenceFrame
	current      *frameBuild
	frames       []*frameBuild
	temporalUnit int
	nextFrame    int
	nextTile     int
}

// Analyze parses a single assembled AV1 OBU stream.
func Analyze(data []byte) *Report {
	return AnalyzeSlices([]NetworkSlice{{ID: "slice-0", Data: data}})
}

// AnalyzeSlices analyzes transport slices without decoding pictures. Slice
// boundaries are retained in the report so frame failures can be attributed to
// the earliest affected boundary.
func AnalyzeSlices(slices []NetworkSlice) *Report {
	data, ends := assembleSlices(slices)
	spans, problems := scanOBUs(data, scanOptions{boundaries: ends})
	report := &Report{
		TotalBytes: len(data),
		Boundaries: append([]int(nil), ends...),
		SliceIDs:   make([]string, len(slices)),
		OBUs:       make([]OBURecord, 0, len(spans)),
	}
	for i, slice := range slices {
		report.SliceIDs[i] = slice.ID
	}
	for _, span := range spans {
		report.OBUs = append(report.OBUs, OBURecord{OBU: span.OBU})
	}
	state := &analyzeState{
		report:       report,
		sliceEnds:    ends,
		data:         data,
		temporalUnit: -1,
	}
	for _, p := range problems {
		state.issue(IssueInvalidHeader, SeverityWarning, p.message, p.offset, "", "", "")
	}
	for _, span := range spans {
		state.consume(span)
		record := &report.OBUs[span.Index]
		record.Complete = span.Complete
		record.Truncated = span.Truncated
		if span.Error != "" {
			record.Error = span.Error
		}
	}
	if state.current != nil {
		state.finishCurrent()
	}
	state.buildBreak()
	return report
}

func assembleSlices(slices []NetworkSlice) ([]byte, []int) {
	total := 0
	for _, slice := range slices {
		if slice.Data != nil {
			total += len(slice.Data)
		}
	}
	data := make([]byte, 0, total)
	ends := make([]int, 0, len(slices))
	for _, slice := range slices {
		data = append(data, slice.Data...)
		ends = append(ends, len(data))
	}
	return data, ends
}

func (s *analyzeState) consume(span *obuSpan) {
	switch span.Type {
	case OBUTemporalDelimiter:
		if s.current != nil {
			s.finishCurrent()
			s.current = nil
		}
		s.temporalUnit++
	case OBUSequenceHeader:
		if span.Truncated {
			s.issue(IssueTruncatedOBU, SeverityError, "truncated sequence header", span.Offset+span.Size, span.ID, "", "")
			s.drop(span.ID, "truncated_sequence_header")
			span.Error = "truncated sequence header"
			return
		}
		info, err := parseSequenceHeader(span.ID, span.payload)
		if err != nil {
			s.issue(IssueInvalidHeader, SeverityError, "invalid sequence header: "+err.Error(), span.Offset, span.ID, "", "")
			span.Error = err.Error()
			return
		}
		s.seq = info
		s.seqOBUID = span.ID
	case OBUFrameHeader:
		s.consumeFrameHeader(span)
	case OBUTileGroup:
		s.consumeTileGroup(span)
	case OBUFrame:
		s.consumeFrameOBU(span)
	case OBUMetadata:
		if span.Truncated {
			s.issue(IssueTruncatedMetadata, SeverityWarning, "truncated metadata dropped; frame decoding is unaffected", span.Offset+span.Size, span.ID, "", "")
			s.drop(span.ID, "truncated_metadata")
		}
	case OBURedundantFrameHdr, OBUTileList:
		s.issue(IssueUnsupportedOBU, SeverityWarning, span.Type.String()+" is not part of the playable prefix", span.Offset, span.ID, "", "")
		s.drop(span.ID, "unsupported")
	case OBUPadding:
		// Padding is intentionally ignored.
	}
}

func (s *analyzeState) consumeFrameHeader(span *obuSpan) {
	if span.Truncated {
		s.issue(IssueTruncatedOBU, SeverityError, "truncated frame header", span.Offset, span.ID, "", "")
	}
	if s.current != nil {
		hash := sha256.Sum256(span.payload)
		if !span.Truncated && s.current.header != nil && !s.current.record.Complete && hash == s.current.headerHash {
			s.current.record.HeaderOBUIDs = append(s.current.record.HeaderOBUIDs, span.ID)
			s.current.record.OBUIDs = append(s.current.record.OBUIDs, span.ID)
			s.current.record.EndOffset = span.Offset + span.Size
			record := &s.report.OBUs[span.Index]
			record.FrameID = s.current.record.ID
			record.DependsOn = s.frameDependencies(s.current)
			record.Duplicate = true
			record.Dropped = true
			record.DropReason = "duplicate_frame_header"
			s.issue(IssueDuplicateOBU, SeverityInfo, "duplicate frame header ignored", span.Offset, span.ID, s.current.record.ID, "")
			return
		}
		s.finishCurrent()
		s.current = nil
	}

	frame := s.newFrame(span)
	s.current = frame
	s.frames = append(s.frames, frame)
	s.nextFrame++
	record := &s.report.OBUs[span.Index]
	record.FrameID = frame.record.ID
	record.DependsOn = s.frameDependencies(frame)

	if span.Truncated {
		frame.corrupt = true
		frame.record.Error = "truncated frame header"
		frame.record.failureOffset = span.Offset + span.Size
		return
	}
	if s.seq == nil {
		frame.corrupt = true
		frame.record.Error = "frame header before sequence header"
		frame.record.failureOffset = span.Offset + span.Size
		s.issue(IssueFrameParse, SeverityError, frame.record.Error, span.Offset, span.ID, frame.record.ID, "")
		return
	}
	h, err := parseFrameHeader(span.payload, s.seq, &s.refs, span.TemporalID, span.SpatialID)
	if err != nil {
		frame.corrupt = true
		frame.record.Error = "frame header parse: " + err.Error()
		frame.record.failureOffset = span.Offset + span.Size
		s.issue(IssueFrameParse, SeverityError, frame.record.Error, span.Offset, span.ID, frame.record.ID, "")
		return
	}
	frame.header = h
	frame.headerHash = sha256.Sum256(span.payload)
	frame.record.KeyFrame = h.KeyFrame
	frame.record.Width = h.Width
	frame.record.Height = h.Height
	frame.record.TileCols = h.Tiles.Cols
	frame.record.TileRows = h.Tiles.Rows
	record.DependsOn = s.frameDependencies(frame)
	if h.ShowExisting {
		frame.record.ShowExisting = true
		frame.record.Complete = s.showExistingComplete(frame, h)
		record.DependsOn = s.frameDependencies(frame)
	}
}

func (s *analyzeState) newFrame(span *obuSpan) *frameBuild {
	index := s.nextFrame
	tu := s.temporalUnit
	if tu < 0 {
		tu = 0
	}
	frame := &frameBuild{
		record: FrameRecord{
			ID:            fmt.Sprintf("frame-%d", index),
			Index:         index,
			TemporalUnit:  tu,
			StartOffset:   span.Offset,
			EndOffset:     span.Offset + span.Size,
			HeaderOBUIDs:  []string{span.ID},
			OBUIDs:        []string{span.ID},
			TileIDs:       []string{},
			DependsOn:     []string{},
			failureOffset: -1,
		},
		groupByHash: make(map[[32]byte]*groupBuild),
		coverage:    make(map[int]*TileRecord),
		tileHashes:  make(map[int][32]byte),
	}
	if s.seq != nil {
		frame.record.DependsOn = append(frame.record.DependsOn, s.seqOBUID)
	}
	for _, slot := range frameSlotsForHeader(frame.header) {
		if slot >= 0 && slot < len(s.refs) && s.refs[slot].Valid {
			frame.record.DependsOn = appendUnique(frame.record.DependsOn, s.refs[slot].FrameID)
		}
	}
	return frame
}
