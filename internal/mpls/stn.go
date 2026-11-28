package mpls

import "fmt"

// STN_table() layout:
//
//	length(16) reserved(16)
//	counts: video, audio, pg, ig, secondary_audio, secondary_video,
//	        pip_pg (8 x 8 bits), reserved(40)
//	for each stream: StreamEntry() then StreamAttributes()
func parseSTNTable(r *reader) (*STNTable, error) {
	start := r.pos
	length, err := r.u16()
	if err != nil {
		return nil, err
	}
	if err := r.skip(2); err != nil { // reserved
		return nil, err
	}
	counts := make([]byte, 8)
	for i := range counts {
		if counts[i], err = r.u8(); err != nil {
			return nil, err
		}
	}
	if err := r.skip(5); err != nil { // reserved
		return nil, err
	}

	kinds := []StreamKind{
		KindVideo, KindAudio, KindSubtitle, KindIG,
		KindSecondaryAudio, KindSecondaryVideo, KindPiPSubtitle, KindOther,
	}
	tbl := &STNTable{}
	for group, kind := range kinds {
		for i := 0; i < int(counts[group]); i++ {
			entry, err := parseStreamEntry(r)
			if err != nil {
				return nil, fmt.Errorf("mpls: stn %s[%d] entry: %w", kind, i, err)
			}
			attrs, err := parseStreamAttributes(r)
			if err != nil {
				return nil, fmt.Errorf("mpls: stn %s[%d] attrs: %w", kind, i, err)
			}
			tbl.Streams = append(tbl.Streams, Stream{
				Kind:    kind,
				Index:   i,
				Entry:   *entry,
				Attrs:   *attrs,
				Default: i == 0, // first entry of a kind is the fallback default
			})
		}
	}
	r.pos = start + 2 + int(length) // tolerate trailing padding
	return tbl, nil
}

func parseStreamEntry(r *reader) (*StreamEntry, error) {
	start := r.pos
	length, err := r.u8()
	if err != nil {
		return nil, err
	}
	st, err := r.u8()
	if err != nil {
		return nil, err
	}
	e := &StreamEntry{StreamType: st}
	switch st {
	case 0x01: // elementary stream of the PlayItem
		pid, err := r.u16()
		if err != nil {
			return nil, err
		}
		e.PID = pid & 0x1FFF
	case 0x02: // elementary stream of a SubPath
		if e.SubPathID, err = r.u8(); err != nil {
			return nil, err
		}
		if e.SubClipID, err = r.u8(); err != nil {
			return nil, err
		}
		pid, err := r.u8()
		if err != nil {
			return nil, err
		}
		e.PID = uint16(pid)
	case 0x03, 0x04: // pip: subpath id then pid byte
		if e.SubPathID, err = r.u8(); err != nil {
			return nil, err
		}
		pid, err := r.u8()
		if err != nil {
			return nil, err
		}
		e.PID = uint16(pid)
	default:
		return nil, fmt.Errorf("unknown stream_type 0x%02x", st)
	}
	r.pos = start + 1 + int(length)
	return e, nil
}

func parseStreamAttributes(r *reader) (*StreamAttributes, error) {
	start := r.pos
	length, err := r.u8()
	if err != nil {
		return nil, err
	}
	coding, err := r.u8()
	if err != nil {
		return nil, err
	}
	a := &StreamAttributes{CodingType: coding}
	switch coding {
	case 0x02, 0x1B, 0x24, 0xEA: // MPEG-2 / AVC / HEVC / VC-1 video
		fr, err := r.u8()
		if err != nil {
			return nil, err
		}
		a.VideoFormat, a.FrameRate = fr>>4, fr&0x0F
		ar, err := r.u8()
		if err != nil {
			return nil, err
		}
		a.AspectRatio = ar >> 4
	case 0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0xA1, 0xA2: // audio
		fr, err := r.u8()
		if err != nil {
			return nil, err
		}
		a.AudioFormat, a.SampleRate = fr>>4, fr&0x0F
		lang, err := r.bytes(3)
		if err != nil {
			return nil, err
		}
		a.Language = string(lang)
	case 0x90, 0x91: // PG / IG subtitle
		lang, err := r.bytes(3)
		if err != nil {
			return nil, err
		}
		a.Language = string(lang)
	case 0x92: // text subtitle
		if a.CharCode, err = r.u8(); err != nil {
			return nil, err
		}
		lang, err := r.bytes(3)
		if err != nil {
			return nil, err
		}
		a.Language = string(lang)
	}
	r.pos = start + 1 + int(length)
	return a, nil
}
