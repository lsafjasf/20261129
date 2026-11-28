package bd

import (
	"fmt"
	"strings"
)

// ParseCLPI parses the clip packet count, SequenceInfo and ProgramInfo stream
// table from a Blu-ray CLPI file.
func ParseCLPI(data []byte) (*ClipInfo, error) {
	if len(data) < 28 {
		return nil, fmt.Errorf("CLPI header is truncated")
	}
	if string(data[:4]) != "HDMV" {
		return nil, fmt.Errorf("invalid CLPI magic %q", data[:4])
	}

	info := &ClipInfo{}
	if len(data) >= 60 {
		info.SourcePackets = be32(data[56:60])
	}

	seqStart := int(be32(data[8:12]))
	if seqStart != 0 {
		segments, err := parseSequenceInfo(data, seqStart)
		if err != nil {
			return nil, err
		}
		info.Segments = segments
	}

	progStart := int(be32(data[12:16]))
	if progStart != 0 && progStart+6 <= len(data) {
		info.Streams = parseProgramInfo(data, progStart)
	}
	return info, nil
}

func parseSequenceInfo(data []byte, start int) ([]Segment, error) {
	end, err := sectionEnd(data, start, "SequenceInfo")
	if err != nil {
		return nil, err
	}
	if start+6 > end {
		return nil, fmt.Errorf("SequenceInfo header is truncated")
	}

	atcCount := int(data[start+5])
	pos := start + 6
	segments := make([]Segment, 0)
	for i := 0; i < atcCount; i++ {
		if pos+6 > end {
			return nil, fmt.Errorf("ATC sequence %d header is truncated", i)
		}
		stcCount := int(data[pos+4])
		stcOffset := data[pos+5]
		pos += 6
		for j := 0; j < stcCount; j++ {
			if pos+14 > end {
				return nil, fmt.Errorf("ATC sequence %d STC sequence %d is truncated", i, j)
			}
			segments = append(segments, Segment{
				ATCIndex:          i,
				STCID:             stcOffset + uint8(j),
				PCRPID:            be16(data[pos : pos+2]),
				SPNStart:          be32(data[pos+2 : pos+6]),
				PresentationStart: be32(data[pos+6 : pos+10]),
				PresentationEnd:   be32(data[pos+10 : pos+14]),
			})
			pos += 14
		}
	}
	return segments, nil
}

func parseProgramInfo(data []byte, start int) []ClipStream {
	end, err := sectionEnd(data, start, "ProgramInfo")
	if err != nil || start+6 > end {
		return nil
	}

	count := int(data[start+5])
	pos := start + 6
	streams := make([]ClipStream, 0)
	for i := 0; i < count; i++ {
		if pos+8 > end {
			return streams
		}
		streamCount := int(data[pos+6])
		pos += 8
		for j := 0; j < streamCount; j++ {
			if pos+3 > end {
				return streams
			}
			pid := be16(data[pos : pos+2])
			codingLen := int(data[pos+2])
			codingEnd := pos + 3 + codingLen
			if codingLen < 1 || codingEnd > end {
				return streams
			}
			coding := data[pos+3 : codingEnd]
			stream := ClipStream{PID: pid, CodingType: coding[0]}
			switch coding[0] {
			case 0x03, 0x04, 0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0xa1, 0xa2, 0x92:
				if len(coding) >= 5 {
					stream.Language = strings.TrimRight(string(coding[2:5]), "\x00")
				}
			case 0x90, 0x91:
				if len(coding) >= 4 {
					stream.Language = strings.TrimRight(string(coding[1:4]), "\x00")
				}
			}
			streams = append(streams, stream)
			pos = codingEnd
		}
	}
	return streams
}

func (c *ClipInfo) SegmentForSTC(stcID uint8) (Segment, bool) {
	for _, segment := range c.Segments {
		if segment.STCID == stcID {
			return segment, true
		}
	}
	return Segment{}, false
}

func (c *ClipInfo) SegmentContaining(ticks uint32) (Segment, bool) {
	for _, segment := range c.Segments {
		if ticks >= segment.PresentationStart && ticks <= segment.PresentationEnd {
			return segment, true
		}
	}
	return Segment{}, false
}
