package av1prefix

import "fmt"

func (s *analyzeState) finishCurrent() {
	frame := s.current
	if frame == nil || frame.finished {
		return
	}
	frame.finished = true
	frame.record.DependsOn = s.frameDependencies(frame)

	if frame.header == nil {
		frame.record.Complete = false
		if frame.record.Error == "" {
			frame.record.Error = "frame has no usable header"
		}
	} else if frame.header.ShowExisting {
		if !frame.record.Complete && frame.record.Error == "" {
			frame.record.Error = "show_existing_frame references an unavailable frame"
		}
	} else if frame.corrupt {
		frame.record.Complete = false
		if frame.record.Error == "" {
			frame.record.Error = "frame contains conflicting tile data"
		}
	} else {
		numTiles := frame.header.Tiles.Cols * frame.header.Tiles.Rows
		var missing []int
		for number := 0; number < numTiles; number++ {
			if _, ok := frame.coverage[number]; !ok {
				missing = append(missing, number)
			}
		}
		if len(missing) == 0 {
			frame.record.Complete = true
			frame.record.Error = ""
		} else {
			frame.record.Complete = false
			frame.record.failureOffset = frame.record.EndOffset
			frame.record.Error = fmt.Sprintf("%d of %d tiles are missing", len(missing), numTiles)
			for _, number := range missing {
				id := fmt.Sprintf("tile-%d", s.nextTile)
				s.nextTile++
				s.report.Tiles = append(s.report.Tiles, TileRecord{
					ID:       id,
					FrameID:  frame.record.ID,
					Number:   number,
					Col:      number % frame.header.Tiles.Cols,
					Row:      number / frame.header.Tiles.Cols,
					Offset:   -1,
					Complete: false,
				})
				frame.record.TileIDs = append(frame.record.TileIDs, id)
			}
			first := missing[0]
			s.issue(IssueMissingTile, SeverityError, fmt.Sprintf("%s (first missing tile %d)", frame.record.Error, first), frame.record.EndOffset, "", frame.record.ID, "")
		}
	}

	if frame.record.failureOffset < 0 {
		frame.record.failureOffset = frame.record.EndOffset
	}
	if frame.record.Complete {
		s.updateReferences(frame)
	}
}

func (s *analyzeState) showExistingComplete(frame *frameBuild, h *frameHeaderInfo) bool {
	slot := h.FrameToShow
	if slot < 0 || slot >= len(s.refs) || !s.refs[slot].Valid {
		frame.record.Error = fmt.Sprintf("show_existing_frame references invalid slot %d", slot)
		frame.record.failureOffset = frame.record.EndOffset
		s.issue(IssueFrameParse, SeverityError, frame.record.Error, frame.record.StartOffset, "", frame.record.ID, "")
		return false
	}
	ref := s.refs[slot]
	frame.record.KeyFrame = ref.FrameType == frameTypeKey
	frame.record.DependsOn = appendUnique(frame.record.DependsOn, ref.FrameID, ref.OBUID)
	return true
}

func (s *analyzeState) updateReferences(frame *frameBuild) {
	if frame.header == nil || frame.header.ShowExisting || frame.header.RefreshFlags == 0 {
		return
	}
	ref := referenceFrame{
		Valid:         true,
		FrameID:       frame.record.ID,
		OBUID:         frame.record.HeaderOBUIDs[0],
		Width:         frame.record.Width,
		Height:        frame.record.Height,
		UpscaledWidth: frame.header.UpscaledWidth,
		RenderWidth:   frame.header.RenderWidth,
		RenderHeight:  frame.header.RenderHeight,
		FrameType:     frame.header.FrameType,
		OrderHint:     frame.header.OrderHint,
	}
	for slot := 0; slot < numRefFrames; slot++ {
		if frame.header.RefreshFlags&(1<<slot) != 0 {
			s.refs[slot] = ref
		}
	}
}

func (s *analyzeState) frameDependencies(frame *frameBuild) []string {
	deps := []string{}
	if s.seqOBUID != "" {
		deps = append(deps, s.seqOBUID)
	}
	for _, slot := range frameSlotsForHeader(frame.header) {
		if slot < 0 || slot >= len(s.refs) || !s.refs[slot].Valid {
			continue
		}
		deps = appendUnique(deps, s.refs[slot].FrameID, s.refs[slot].OBUID)
	}
	return deps
}

func frameSlotsForHeader(h *frameHeaderInfo) []int {
	if h == nil {
		return nil
	}
	if h.ShowExisting {
		return []int{h.FrameToShow}
	}
	return h.RefSlots
}

func (s *analyzeState) issue(kind IssueKind, severity IssueSeverity, message string, offset int, obuID, frameID, tileID string) {
	s.report.Issues = append(s.report.Issues, Issue{
		Kind:          kind,
		Severity:      severity,
		Message:       message,
		Offset:        offset,
		BoundaryIndex: s.boundaryForOffset(offset),
		OBUID:         obuID,
		FrameID:       frameID,
		TileID:        tileID,
	})
}

func (s *analyzeState) boundaryForOffset(offset int) int {
	for i, end := range s.sliceEnds {
		if end >= offset {
			return i
		}
	}
	if len(s.sliceEnds) == 0 {
		return -1
	}
	return len(s.sliceEnds) - 1
}

func (s *analyzeState) drop(obuID, reason string) {
	for i := range s.report.OBUs {
		if s.report.OBUs[i].ID == obuID {
			s.report.OBUs[i].Dropped = true
			s.report.OBUs[i].DropReason = reason
			return
		}
	}
}

func (s *analyzeState) buildBreak() {
	for _, frame := range s.frames {
		if frame.record.Complete || frame.finished == false {
			continue
		}
		offset := frame.record.failureOffset
		if offset < 0 {
			offset = frame.record.EndOffset
		}
		index := s.boundaryForOffset(offset)
		if index < 0 {
			continue
		}
		if s.report.FirstBreak != nil && s.report.FirstBreak.BoundaryIndex <= index {
			continue
		}
		reason := frame.record.Error
		if reason == "" {
			reason = "frame is incomplete"
		}
		obuID := ""
		if len(frame.record.HeaderOBUIDs) > 0 {
			obuID = frame.record.HeaderOBUIDs[0]
		}
		s.report.FirstBreak = &Break{
			BoundaryIndex: index,
			Offset:        s.boundaryOffset(index),
			FrameID:       frame.record.ID,
			OBUID:         obuID,
			Reason:        reason,
		}
	}
	s.report.Frames = make([]FrameRecord, 0, len(s.frames))
	for _, frame := range s.frames {
		s.report.Frames = append(s.report.Frames, frame.record)
	}
}

func (s *analyzeState) boundaryOffset(index int) int {
	if index < 0 || index >= len(s.sliceEnds) {
		return 0
	}
	return s.sliceEnds[index]
}

func appendUnique(dst []string, values ...string) []string {
	for _, value := range values {
		if value == "" {
			continue
		}
		found := false
		for _, existing := range dst {
			if existing == value {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, value)
		}
	}
	return dst
}
