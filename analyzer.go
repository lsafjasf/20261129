package hevcau

import (
	"fmt"
	"sort"
)

// Options controls NAL-unit framing detection.
type Options struct {
	Framing    Framing
	LengthSize int
}

// ParseIssue describes a NAL unit whose headers could not be decoded.
type ParseIssue struct {
	NALIndex int
	Message  string
}

// Issue is an access-unit ordering or cross-slice dependency violation.
type Issue struct {
	Kind     string
	NALIndex int
	Message  string
}

func (i Issue) String() string {
	if i.NALIndex < 0 {
		return i.Message
	}
	return fmt.Sprintf("NAL #%d: %s", i.NALIndex, i.Message)
}

// AccessUnit is one HEVC access unit. NALs preserves the input order, while
// Ordered is the rebuilt picture-internal slice-segment order.
type AccessUnit struct {
	Index        int
	NALs         []*NALUnit
	Ordered      []*NALUnit
	Changed      bool
	BeforeIssues []Issue
	AfterIssues  []Issue
}

// Stream is a parsed HEVC byte stream.
type Stream struct {
	Data        []byte
	Framing     Framing
	LengthSize  int
	NALs        []*NALUnit
	AUs         []*AccessUnit
	SPS         map[uint32]*SPS
	PPS         map[uint32]*PPS
	ParseIssues []ParseIssue
}

func Analyze(data []byte, opts Options) (*Stream, error) {
	raws, framing, lengthSize, err := splitNALs(data, opts.Framing, opts.LengthSize)
	if err != nil {
		return nil, err
	}

	s := &Stream{
		Data:       data,
		Framing:    framing,
		LengthSize: lengthSize,
		SPS:        make(map[uint32]*SPS),
		PPS:        make(map[uint32]*PPS),
	}

	for i, raw := range raws {
		typ, layerID, tidPlus1, err := parseNALHeader(raw.data)
		n := &NALUnit{
			Index:           i,
			Offset:          raw.offset,
			Raw:             raw.data,
			Type:            typ,
			LayerID:         layerID,
			TemporalIDPlus1: tidPlus1,
		}
		if err != nil {
			n.ParseErr = err
			s.ParseIssues = append(s.ParseIssues, ParseIssue{NALIndex: i, Message: err.Error()})
			s.NALs = append(s.NALs, n)
			continue
		}

		switch typ {
		case nalTypeSPS:
			sps, err := parseSPS(raw.data)
			if err != nil {
				n.ParseErr = err
				s.ParseIssues = append(s.ParseIssues, ParseIssue{NALIndex: i, Message: "SPS: " + err.Error()})
			} else {
				s.SPS[sps.ID] = sps
			}
		case nalTypePPS:
			pps, err := parsePPS(raw.data)
			if err != nil {
				n.ParseErr = err
				s.ParseIssues = append(s.ParseIssues, ParseIssue{NALIndex: i, Message: "PPS: " + err.Error()})
			} else {
				s.PPS[pps.ID] = pps
			}
		default:
			if n.IsVCL() {
				header, err := parseSliceHeader(n, s.SPS, s.PPS)
				n.Slice = header
				if err != nil {
					n.ParseErr = err
					s.ParseIssues = append(s.ParseIssues, ParseIssue{NALIndex: i, Message: "slice: " + err.Error()})
				}
			}
		}
		s.NALs = append(s.NALs, n)
	}

	s.AUs = buildAccessUnits(s.NALs)
	for i, au := range s.AUs {
		au.Index = i
		au.BeforeIssues = validateAccessUnit(au, au.NALs)
		s.rebuildOrder(au)
		au.AfterIssues = validateAccessUnit(au, au.Ordered)
	}
	return s, nil
}

func isPrefixNAL(typ uint8) bool {
	return typ == nalTypeVPS || typ == nalTypeSPS || typ == nalTypePPS ||
		typ == nalTypeAUD || typ == nalTypePrefixSEI
}

func buildAccessUnits(nals []*NALUnit) []*AccessUnit {
	var aus []*AccessUnit
	var current []*NALUnit
	hasVCL := false
	lastVCL := -1

	flush := func() {
		if len(current) == 0 {
			return
		}
		aus = append(aus, &AccessUnit{NALs: current})
		current = nil
		hasVCL = false
		lastVCL = -1
	}

	for _, n := range nals {
		if n.IsVCL() && n.Slice != nil && n.Slice.First && hasVCL {
			split := len(current)
			for i := lastVCL + 1; i < len(current); i++ {
				if isPrefixNAL(current[i].Type) {
					split = i
					break
				}
			}
			if split > 0 {
				aus = append(aus, &AccessUnit{NALs: current[:split]})
			}
			current = current[split:]
			hasVCL = false
			lastVCL = -1
		}
		current = append(current, n)
		if n.IsVCL() {
			hasVCL = true
			lastVCL = len(current) - 1
		}
	}
	flush()
	return aus
}

func (s *Stream) rebuildOrder(au *AccessUnit) {
	au.Ordered = append([]*NALUnit(nil), au.NALs...)
	if hasMultipleLayers(au.NALs) {
		return
	}
	var slots []int
	var segments []*NALUnit
	complete := true
	for i, n := range au.NALs {
		if !n.IsVCL() {
			continue
		}
		if n.Slice == nil || !n.Slice.Complete {
			complete = false
			continue
		}
		slots = append(slots, i)
		segments = append(segments, n)
	}
	if !complete || len(segments) < 2 {
		return
	}

	sort.SliceStable(segments, func(i, j int) bool {
		a, b := segments[i].Slice, segments[j].Slice
		if a.First != b.First {
			return a.First
		}
		if a.Address != b.Address {
			return a.Address < b.Address
		}
		if a.Dependent != b.Dependent {
			return !a.Dependent
		}
		return segments[i].Index < segments[j].Index
	})

	for i, slot := range slots {
		au.Ordered[slot] = segments[i]
		if au.NALs[slot] != segments[i] {
			au.Changed = true
		}
	}
}

func hasMultipleLayers(nals []*NALUnit) bool {
	var layer uint8
	haveLayer := false
	for _, n := range nals {
		if !n.IsVCL() {
			continue
		}
		if !haveLayer {
			layer = n.LayerID
			haveLayer = true
			continue
		}
		if n.LayerID != layer {
			return true
		}
	}
	return false
}
