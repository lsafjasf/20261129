package av1

import (
	"bytes"
	"fmt"
)

// Analyze parses a low-overhead AV1 stream and reports every frame header in
// bitstream order. Semantic errors are returned in Report.Issues; only OBU
// framing or input errors are returned as an error.
func Analyze(data []byte) (*Report, error) {
	obus, err := SplitOBUs(data)
	if err != nil {
		return nil, err
	}
	return AnalyzeOBUs(obus), nil
}

// AnalyzeOBUs analyzes already framed AV1 OBUs.
func AnalyzeOBUs(obus []OBU) *Report {
	return AnalyzeTemporalUnits(SplitTemporalUnits(obus))
}

// AnalyzeTemporalUnits analyzes temporal units in stream order.
func AnalyzeTemporalUnits(units []TemporalUnit) *Report {
	a := &analyzer{}
	for _, unit := range units {
		for _, obu := range unit.OBUs {
			switch obu.Type {
			case OBUSequenceHeader:
				a.addSequenceHeader(unit.Index, obu)
			case OBUFrameHeader, OBUFrame:
				a.addFrame(unit.Index, obu)
			}
		}
	}
	return &a.report
}

type analyzer struct {
	report       Report
	active       ParameterSet
	hasActive    bool
	seq          *sequenceInfo
	refs         [8]referenceFrame
	lastGen      uint64
	hasLastGen   bool
	lastWidth    int
	lastHeight   int
	hasLastSize  bool
	needKeyFrame bool
}

func (a *analyzer) addSequenceHeader(tu int, obu OBU) {
	seq, err := parseSequenceHeader(obu.Payload)
	if err != nil {
		a.report.Issues = append(a.report.Issues, Issue{
			TemporalUnit:     tu,
			FrameIndex:       len(a.report.Frames),
			ConfigGeneration: a.active.Generation,
			Kind:             IssueInvalidSequenceHeader,
			Message:          err.Error(),
		})
		return
	}

	hash := sequenceHash(seq.raw)
	if a.hasActive && hash == a.active.Hash && bytes.Equal(seq.raw, a.active.Data) {
		a.seq = seq
		return
	}

	generation := uint64(1)
	if a.hasActive {
		generation = a.active.Generation + 1
	}
	ps := seq.parameterSet(generation)
	a.report.ParameterSets = append(a.report.ParameterSets, ps)
	a.active = ps
	a.hasActive = true
	a.seq = seq
	a.refs = [8]referenceFrame{}
	a.needKeyFrame = true
}

func (a *analyzer) addFrame(tu int, obu OBU) {
	index := len(a.report.Frames)
	if !a.hasActive || a.seq == nil {
		a.report.Issues = append(a.report.Issues, Issue{
			TemporalUnit: tu,
			FrameIndex:   index,
			Kind:         IssueMissingSequenceHeader,
			Message:      "frame header appears before any sequence header",
		})
		a.report.Frames = append(a.report.Frames, FrameInfo{
			TemporalUnit: tu,
			Index:        index,
			TemporalID:   obu.TemporalID,
			SpatialID:    obu.SpatialID,
		})
		return
	}

	h, parseErr := parseFrameHeader(obu.Payload, a.seq, &a.refs,
		obu.TemporalID, obu.SpatialID)
	info := FrameInfo{
		TemporalUnit:     tu,
		Index:            index,
		ConfigGeneration: a.active.Generation,
		ParameterSetHash: a.active.Hash,
		TemporalID:       obu.TemporalID,
		SpatialID:        obu.SpatialID,
	}
	if h != nil {
		info.FrameType = h.frameType
		info.KeyFrame = h.frameType == FrameKey && !h.showExisting
		info.ShowFrame = h.showFrame
		info.ShowExistingFrame = h.showExisting
		info.Width = h.width
		info.Height = h.height
		info.CodedWidth = h.codedWidth
		info.RenderWidth = h.renderWidth
		info.RenderHeight = h.renderHeight
	}
	info.Valid = parseErr == nil

	keyFrame := info.KeyFrame
	configChanged := a.hasLastGen && info.ConfigGeneration != a.lastGen
	sizeChanged := a.hasLastSize && info.Width > 0 && info.Height > 0 &&
		(info.Width != a.lastWidth || info.Height != a.lastHeight) &&
		!info.ShowExistingFrame

	if parseErr != nil {
		a.addIssue(tu, index, info.ConfigGeneration, IssueInvalidFrameHeader, parseErr.Error())
		info.Valid = false
		a.needKeyFrame = true
	}

	if info.ShowExistingFrame && parseErr == nil {
		ref := a.refs[h.frameToShow]
		if !ref.valid || ref.configGeneration != info.ConfigGeneration {
			a.addIssue(tu, index, info.ConfigGeneration, IssueMissingReference,
				fmt.Sprintf("show_existing_frame slot %d is from a different configuration", h.frameToShow))
			info.Valid = false
			a.needKeyFrame = true
		}
	}

	if configChanged {
		legal := keyFrame && parseErr == nil
		a.addTransition(info, a.lastGen, legal, transitionReason(legal, true))
		if !legal {
			a.addIssue(tu, index, info.ConfigGeneration, IssueConfigWithoutKeyFrame,
				"new sequence-header generation starts without a key frame")
			info.Valid = false
			a.needKeyFrame = true
		}
	}
	if sizeChanged {
		legal := keyFrame && parseErr == nil
		if !configChanged {
			a.addTransition(info, info.ConfigGeneration, legal, transitionReason(legal, false))
		}
		if !legal && !configChanged {
			a.addIssue(tu, index, info.ConfigGeneration, IssueResolutionWithoutKey,
				fmt.Sprintf("resolution changes from %dx%d to %dx%d without a key frame",
					a.lastWidth, a.lastHeight, info.Width, info.Height))
			info.Valid = false
			a.needKeyFrame = true
		}
	}

	if a.needKeyFrame && !keyFrame {
		if parseErr == nil && !configChanged && !sizeChanged {
			a.addIssue(tu, index, info.ConfigGeneration, IssueMissingKeyFrame,
				"stream requires a key frame before this frame")
		}
		info.Valid = false
		a.needKeyFrame = true
	}
	if keyFrame && parseErr == nil {
		a.needKeyFrame = false
	}

	if info.Valid && !info.ShowExistingFrame {
		if keyFrame && h.showFrame {
			a.refs = [8]referenceFrame{}
		}
		a.updateReferences(h, info)
	}
	if !info.ShowExistingFrame && info.Width > 0 && info.Height > 0 {
		a.lastWidth = info.Width
		a.lastHeight = info.Height
		a.hasLastSize = true
	}
	a.lastGen = info.ConfigGeneration
	a.hasLastGen = true
	a.report.Frames = append(a.report.Frames, info)
}

func (a *analyzer) updateReferences(h *frameHeader, info FrameInfo) {
	for i := 0; i < 8; i++ {
		if h.refreshFrameFlags&(1<<i) == 0 {
			continue
		}
		a.refs[i] = referenceFrame{
			valid:            true,
			frameType:        h.frameType,
			width:            h.width,
			height:           h.height,
			codedWidth:       h.codedWidth,
			renderWidth:      h.renderWidth,
			renderHeight:     h.renderHeight,
			configGeneration: info.ConfigGeneration,
			frameID:          h.frameID,
			orderHint:        h.orderHint,
		}
	}
}

func (a *analyzer) addIssue(tu, frame int, generation uint64, kind, message string) {
	a.report.Issues = append(a.report.Issues, Issue{
		TemporalUnit:     tu,
		FrameIndex:       frame,
		ConfigGeneration: generation,
		Kind:             kind,
		Message:          message,
	})
}

func (a *analyzer) addTransition(info FrameInfo, fromGeneration uint64, legal bool, reason string) {
	a.report.Transitions = append(a.report.Transitions, Transition{
		TemporalUnit:   info.TemporalUnit,
		FrameIndex:     info.Index,
		FromGeneration: fromGeneration,
		ToGeneration:   info.ConfigGeneration,
		FromWidth:      a.lastWidth,
		FromHeight:     a.lastHeight,
		ToWidth:        info.Width,
		ToHeight:       info.Height,
		KeyFrame:       info.KeyFrame,
		Legal:          legal,
		Reason:         reason,
	})
}

func transitionReason(legal, config bool) string {
	switch {
	case legal && config:
		return "key frame starts the new sequence-header generation"
	case legal:
		return "key frame changes resolution"
	case config:
		return "new sequence-header generation has no key frame"
	default:
		return "resolution change has no key frame"
	}
}
