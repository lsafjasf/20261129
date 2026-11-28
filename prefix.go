package av1prefix

import (
	"fmt"
	"sort"
)

// RebuildPlayablePrefix reconstructs the longest clean OBU prefix ending before
// the first frame-breaking boundary. It copies OBU bytes and never invokes a
// video decoder.
func RebuildPlayablePrefix(slices []NetworkSlice) (*PlayablePrefix, error) {
	report := AnalyzeSlices(slices)
	data, _ := assembleSlices(slices)
	return rebuildFromReport(report, data)
}

// RebuildPlayablePrefixBytes is the single-buffer convenience form.
func RebuildPlayablePrefixBytes(data []byte) (*PlayablePrefix, error) {
	return RebuildPlayablePrefix([]NetworkSlice{{ID: "slice-0", Data: data}})
}

// BuildPlayablePrefix is an alias for RebuildPlayablePrefixBytes.
func BuildPlayablePrefix(data []byte) (*PlayablePrefix, error) {
	return RebuildPlayablePrefixBytes(data)
}

func rebuildFromReport(report *Report, data []byte) (*PlayablePrefix, error) {
	if report == nil || len(report.Frames) == 0 {
		return nil, fmt.Errorf("no AV1 frames found")
	}

	cutoff := len(data)
	if report.FirstBreak != nil {
		cutoff = report.FirstBreak.Offset
	}
	firstKey := -1
	for i, frame := range report.Frames {
		if frame.Complete && frame.KeyFrame && !frame.ShowExisting {
			firstKey = i
			break
		}
	}
	if firstKey < 0 {
		return nil, fmt.Errorf("no complete key frame before the first broken boundary")
	}
	keyStart := report.Frames[firstKey].StartOffset
	if keyStart >= cutoff {
		return nil, fmt.Errorf("first complete key frame starts at the broken boundary")
	}

	includedFrames := make(map[string]bool)
	lastFrameID := ""
	lastFrameEnd := -1
	for i, frame := range report.Frames {
		if i < firstKey || !frame.Complete || frame.StartOffset >= cutoff {
			continue
		}
		includedFrames[frame.ID] = true
		if frame.EndOffset > lastFrameEnd {
			lastFrameEnd = frame.EndOffset
			lastFrameID = frame.ID
		}
	}
	if len(includedFrames) == 0 {
		return nil, fmt.Errorf("no complete frame fits before the broken boundary")
	}

	selected := make(map[string]bool)
	for _, obu := range report.OBUs {
		if obu.Dropped || !obu.Complete {
			continue
		}
		if obu.FrameID != "" {
			if includedFrames[obu.FrameID] && !obu.Duplicate {
				selected[obu.ID] = true
			}
			continue
		}
		switch obu.Type {
		case OBUSequenceHeader:
			if obu.Offset <= keyStart {
				selected[obu.ID] = true
			}
		case OBUTemporalDelimiter:
			if lastFrameEnd >= 0 && obu.Offset <= lastFrameEnd {
				selected[obu.ID] = true
			}
		case OBUMetadata:
			if lastFrameEnd >= 0 && obu.Offset <= lastFrameEnd {
				selected[obu.ID] = true
			}
		}
	}

	var out []byte
	var omitted []string
	for _, obu := range report.OBUs {
		if selected[obu.ID] {
			if obu.Offset < 0 || obu.Size <= 0 || obu.Offset+obu.Size > len(data) {
				return nil, fmt.Errorf("invalid byte range for %s", obu.ID)
			}
			out = append(out, data[obu.Offset:obu.Offset+obu.Size]...)
			continue
		}
		omitted = append(omitted, obu.ID)
	}

	check := AnalyzeSlices([]NetworkSlice{{ID: "playable-prefix", Data: out}})
	if len(check.Frames) == 0 || !allFramesComplete(check) {
		return nil, fmt.Errorf("reconstructed prefix failed structural validation")
	}
	if check.FirstBreak != nil {
		return nil, fmt.Errorf("reconstructed prefix still contains a broken frame: %s", check.FirstBreak.Reason)
	}

	sort.Strings(omitted)
	return &PlayablePrefix{
		Data:          out,
		FrameCount:    len(includedFrames),
		LastFrameID:   lastFrameID,
		EndOffset:     lastFrameEnd,
		Report:        report,
		DroppedOBUIDs: omitted,
	}, nil
}

func allFramesComplete(report *Report) bool {
	for _, frame := range report.Frames {
		if !frame.Complete {
			return false
		}
	}
	return true
}
