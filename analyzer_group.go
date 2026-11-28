package av1prefix

import (
	"crypto/sha256"
	"fmt"
)

func (s *analyzeState) consumeTileGroup(span *obuSpan) {
	if s.current == nil || s.current.header == nil || s.current.header.ShowExisting {
		s.issue(IssueOrphanTileGroup, SeverityWarning, "tile group has no open frame header", span.Offset, span.ID, "", "")
		s.drop(span.ID, "orphan_tile_group")
		return
	}
	s.attachGroup(s.current, span, span.payload, span.PayloadOffset)
}

func (s *analyzeState) consumeFrameOBU(span *obuSpan) {
	if s.current != nil {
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
		s.issue(IssueTruncatedOBU, SeverityError, "truncated frame OBU", span.Offset, span.ID, frame.record.ID, "")
		frame.record.failureOffset = span.Offset + span.Size
	}
	if s.seq == nil {
		frame.corrupt = true
		frame.record.Error = "frame OBU before sequence header"
		frame.record.failureOffset = span.Offset + span.Size
		s.issue(IssueFrameParse, SeverityError, frame.record.Error, span.Offset, span.ID, frame.record.ID, "")
		return
	}
	h, err := parseFrameHeader(span.payload, s.seq, &s.refs, span.TemporalID, span.SpatialID)
	if err != nil {
		frame.corrupt = true
		frame.record.Error = "frame OBU header parse: " + err.Error()
		frame.record.failureOffset = span.Offset + span.Size
		s.issue(IssueFrameParse, SeverityError, frame.record.Error, span.Offset, span.ID, frame.record.ID, "")
		return
	}
	frame.header = h
	frame.record.KeyFrame = h.KeyFrame
	frame.record.Width = h.Width
	frame.record.Height = h.Height
	frame.record.TileCols = h.Tiles.Cols
	frame.record.TileRows = h.Tiles.Rows
	record.DependsOn = s.frameDependencies(frame)
	if h.ShowExisting {
		frame.record.ShowExisting = true
		frame.record.Complete = s.showExistingComplete(frame, h)
		return
	}
	if h.HeaderBytes <= 0 || h.HeaderBytes > len(span.payload) {
		frame.corrupt = true
		frame.record.Error = "frame OBU header exceeds payload"
		frame.record.failureOffset = span.Offset + span.Size
		s.issue(IssueFrameParse, SeverityError, frame.record.Error, span.Offset, span.ID, frame.record.ID, "")
		return
	}
	frame.record.TileGroupOBUIDs = append(frame.record.TileGroupOBUIDs, span.ID)
	s.attachGroup(frame, span, span.payload[h.HeaderBytes:], span.PayloadOffset+h.HeaderBytes)
}

func (s *analyzeState) attachGroup(frame *frameBuild, span *obuSpan, payload []byte, payloadOffset int) {
	parsed := parseTileGroup(payload, frame.header.Tiles, payloadOffset)
	if span.Truncated {
		parsed.Complete = false
		parsed.Tiles = nil
		if parsed.Error == "" {
			parsed.Error = "tile group belongs to a truncated OBU"
		}
	}
	if parsed.Error != "" {
		frame.record.failureOffset = span.Offset + span.Size
		kind := IssueTruncatedTile
		if parsed.Complete {
			kind = IssueFrameParse
		}
		s.issue(kind, SeverityError, parsed.Error, span.Offset, span.ID, frame.record.ID, "")
		record := &s.report.OBUs[span.Index]
		record.Dropped = true
		record.DropReason = "invalid_tile_group"
	}

	group := &groupBuild{
		obu:     span,
		parsed:  parsed,
		hash:    sha256.Sum256(payload),
		tileIDs: []string{},
	}
	record := &s.report.OBUs[span.Index]
	record.FrameID = frame.record.ID
	record.DependsOn = []string{s.seqOBUID}
	if len(frame.record.HeaderOBUIDs) > 0 {
		record.DependsOn = appendUnique(record.DependsOn, frame.record.HeaderOBUIDs...)
	}
	if existing, ok := frame.groupByHash[group.hash]; ok {
		group.duplicate = true
		record.Duplicate = true
		record.Dropped = true
		record.DropReason = "duplicate_tile_group"
		s.issue(IssueDuplicateTileGroup, SeverityInfo, fmt.Sprintf("duplicate tile group for %s ignored", existing.obu.ID), span.Offset, span.ID, frame.record.ID, "")
	} else {
		frame.groupByHash[group.hash] = group
	}

	frame.groups = append(frame.groups, group)
	frame.record.TileGroupOBUIDs = appendUnique(frame.record.TileGroupOBUIDs, span.ID)
	frame.record.OBUIDs = appendUnique(frame.record.OBUIDs, span.ID)
	frame.record.EndOffset = maxInt(frame.record.EndOffset, span.Offset+span.Size)

	for _, tile := range parsed.Tiles {
		tileRecord := s.addTile(frame, group, tile, span, !parsed.Complete)
		if tileRecord != nil {
			group.tileIDs = append(group.tileIDs, tileRecord.ID)
			record.TileIDs = append(record.TileIDs, tileRecord.ID)
			frame.record.TileIDs = append(frame.record.TileIDs, tileRecord.ID)
		}
	}
}

func (s *analyzeState) addTile(frame *frameBuild, group *groupBuild, tile tileData, span *obuSpan, incompleteGroup bool) *TileRecord {
	record := TileRecord{
		ID:       fmt.Sprintf("tile-%d", s.nextTile),
		FrameID:  frame.record.ID,
		OBUID:    span.ID,
		Number:   tile.Number,
		Col:      tile.Col,
		Row:      tile.Row,
		Offset:   tile.Offset,
		Size:     tile.Size,
		Complete: tile.Complete && !incompleteGroup && !span.Truncated,
	}
	s.nextTile++

	var tileHash [32]byte
	haveHash := false
	if tile.Offset >= 0 && tile.Size >= 0 && tile.Offset+tile.Size <= len(s.data) {
		tileHash = sha256.Sum256(s.data[tile.Offset : tile.Offset+tile.Size])
		haveHash = true
	} else {
		record.Complete = false
	}

	if group.duplicate {
		record.Duplicate = true
	} else if _, ok := frame.coverage[tile.Number]; ok {
		if haveHash && frame.tileHashes[tile.Number] == tileHash {
			record.Duplicate = true
			s.issue(IssueDuplicateOBU, SeverityInfo, fmt.Sprintf("tile %d repeated with identical bytes", tile.Number), tile.Offset, span.ID, frame.record.ID, record.ID)
		} else {
			frame.corrupt = true
			frame.record.failureOffset = tile.Offset
			frame.record.Error = fmt.Sprintf("tile %d has conflicting bytes", tile.Number)
			s.issue(IssueConflictingTile, SeverityError, frame.record.Error, tile.Offset, span.ID, frame.record.ID, record.ID)
		}
	} else if record.Complete {
		frame.coverage[tile.Number] = &record
		frame.tileHashes[tile.Number] = tileHash
	}
	s.report.Tiles = append(s.report.Tiles, record)
	return &s.report.Tiles[len(s.report.Tiles)-1]
}
