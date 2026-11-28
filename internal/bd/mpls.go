package bd

import (
	"fmt"
	"strings"
)

// ParseMPLS parses the PlayList and PlayListMark sections of a Blu-ray MPLS
// file. All timestamps are returned as 45 kHz ticks.
func ParseMPLS(data []byte) (*Playlist, error) {
	if len(data) < 40 {
		return nil, fmt.Errorf("MPLS header is truncated")
	}
	if string(data[:4]) != "MPLS" {
		return nil, fmt.Errorf("invalid MPLS magic %q", data[:4])
	}

	listStart := int(be32(data[8:12]))
	markStart := int(be32(data[12:16]))
	listEnd, err := sectionEnd(data, listStart, "PlayList")
	if err != nil {
		return nil, err
	}
	if listStart+10 > listEnd {
		return nil, fmt.Errorf("PlayList header is truncated")
	}

	pl := &Playlist{Version: string(data[4:8])}
	if listStart >= 46 && int(be32(data[40:44])) >= 2 {
		v := data[45]
		pl.PlaybackType = &v
	}

	count := int(be16(data[listStart+6 : listStart+8]))
	pos := listStart + 10
	for i := 0; i < count; i++ {
		if pos+2 > listEnd {
			return nil, fmt.Errorf("PlayItem %d length is missing", i)
		}
		itemLen := int(be16(data[pos : pos+2]))
		itemEnd := pos + 2 + itemLen
		if itemLen < 20 || itemEnd > listEnd {
			return nil, fmt.Errorf("PlayItem %d has invalid length %d", i, itemLen)
		}
		item, err := parsePlayItem(i, data[pos+2:itemEnd])
		if err != nil {
			return nil, err
		}
		pl.PlayItems = append(pl.PlayItems, item)
		pos = itemEnd
	}

	if markStart != 0 {
		marks, err := parseMarks(data, markStart)
		if err != nil {
			return nil, err
		}
		pl.Marks = marks
	}
	return pl, nil
}

func parsePlayItem(index int, item []byte) (PlayItem, error) {
	if len(item) < 20 {
		return PlayItem{}, fmt.Errorf("PlayItem %d is shorter than 20 bytes", index)
	}

	pi := PlayItem{
		Index:               index,
		ClipID:              strings.TrimRight(string(item[0:5]), "\x00"),
		CodecID:             strings.TrimRight(string(item[5:9]), "\x00"),
		STCID:               item[11],
		InTime:              be32(item[12:16]),
		OutTime:             be32(item[16:20]),
		ConnectionCondition: item[10] & 0x0f,
		MultiAngle:          item[10]&0x10 != 0,
	}

	stnOffset := 32
	if pi.MultiAngle && len(item) > 32 {
		angles := int(item[32])
		if angles > 0 {
			stnOffset += 2 + (angles-1)*10
		}
	}
	if stnOffset+16 <= len(item) {
		pi.Counts = StreamCounts{
			Video:          item[stnOffset+4],
			Audio:          item[stnOffset+5],
			PG:             item[stnOffset+6],
			IG:             item[stnOffset+7],
			SecondaryAudio: item[stnOffset+8],
			SecondaryVideo: item[stnOffset+9],
			PIPPG:          item[stnOffset+10],
			DV:             item[stnOffset+11],
		}
		pi.Streams = parsePrimaryStreams(item, stnOffset+16, pi.Counts)
	}
	return pi, nil
}

func parseMarks(data []byte, start int) ([]Mark, error) {
	end, err := sectionEnd(data, start, "PlayListMark")
	if err != nil {
		return nil, err
	}
	if start+6 > end {
		return nil, fmt.Errorf("PlayListMark header is truncated")
	}
	count := int(be16(data[start+4 : start+6]))
	if start+6+count*14 > end {
		return nil, fmt.Errorf("PlayListMark declares %d entries beyond section end", count)
	}

	marks := make([]Mark, 0, count)
	pos := start + 6
	for i := 0; i < count; i++ {
		m := data[pos : pos+14]
		marks = append(marks, Mark{
			Index:       i,
			Type:        m[1],
			PlayItemRef: be16(m[2:4]),
			Time:        be32(m[4:8]),
			PID:         be16(m[8:10]),
			Duration:    be32(m[10:14]),
		})
		pos += 14
	}
	return marks, nil
}

func sectionEnd(data []byte, start int, name string) (int, error) {
	if start <= 0 || start+4 > len(data) {
		return 0, fmt.Errorf("%s offset %d is outside the file", name, start)
	}
	length := int(be32(data[start : start+4]))
	end := start + 4 + length
	if length < 2 || end > len(data) {
		return 0, fmt.Errorf("%s length %d exceeds the file", name, length)
	}
	return end, nil
}

func parsePrimaryStreams(item []byte, pos int, counts StreamCounts) []Stream {
	out := make([]Stream, 0, int(counts.Video)+int(counts.Audio))
	for i := 0; i < int(counts.Video); i++ {
		stream, next, ok := parseStreamAt(item, pos, "video")
		if !ok {
			return out
		}
		out = append(out, stream)
		pos = next
	}
	for i := 0; i < int(counts.Audio); i++ {
		stream, next, ok := parseStreamAt(item, pos, "audio")
		if !ok {
			return out
		}
		out = append(out, stream)
		pos = next
	}
	return out
}

func parseStreamAt(item []byte, pos int, category string) (Stream, int, bool) {
	if pos+1 > len(item) {
		return Stream{}, pos, false
	}
	entryEnd := pos + 1 + int(item[pos])
	if entryEnd > len(item) || pos+1 == entryEnd {
		return Stream{}, pos, false
	}
	entry := item[pos+1 : entryEnd]
	streamType := entry[0]

	var pid uint16
	switch streamType {
	case 1:
		if len(entry) < 3 {
			return Stream{}, pos, false
		}
		pid = be16(entry[1:3])
	case 2:
		if len(entry) < 5 {
			return Stream{}, pos, false
		}
		pid = be16(entry[3:5])
	case 3, 4:
		if len(entry) < 4 {
			return Stream{}, pos, false
		}
		pid = be16(entry[2:4])
	default:
		return Stream{}, pos, false
	}

	if entryEnd+1 > len(item) {
		return Stream{}, pos, false
	}
	codingEnd := entryEnd + 1 + int(item[entryEnd])
	if codingEnd > len(item) || entryEnd+1 == codingEnd {
		return Stream{}, pos, false
	}
	coding := item[entryEnd+1 : codingEnd]
	stream := Stream{Category: category, PID: pid, CodingType: coding[0]}
	fillStreamAttributes(&stream, coding)
	return stream, codingEnd, true
}

func fillStreamAttributes(stream *Stream, coding []byte) {
	switch coding[0] {
	case 0x01, 0x02, 0xea, 0x1b, 0x20, 0x24:
		if len(coding) >= 2 {
			stream.Format = coding[1] >> 4
			stream.Rate = coding[1] & 0x0f
		}
	case 0x03, 0x04, 0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0xa1, 0xa2:
		if len(coding) >= 2 {
			stream.Format = coding[1] >> 4
			stream.Rate = coding[1] & 0x0f
		}
		if len(coding) >= 5 {
			stream.Language = strings.TrimRight(string(coding[2:5]), "\x00")
		}
	case 0x90, 0x91:
		if len(coding) >= 4 {
			stream.Language = strings.TrimRight(string(coding[1:4]), "\x00")
		}
	case 0x92:
		if len(coding) >= 5 {
			stream.Language = strings.TrimRight(string(coding[2:5]), "\x00")
		}
	}
}

func be16(b []byte) uint16 {
	return uint16(b[0])<<8 | uint16(b[1])
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}
