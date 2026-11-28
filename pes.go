package teletext

import "fmt"

func (d *decoder) parsePES(asm *pesAssembly) {
	info := asm.info
	buf := asm.buf
	info.Length = len(buf)

	if len(buf) < 6 {
		d.addPESError(&info, "truncated-pes", "PES header is shorter than 6 bytes",
			info.TSIndex, info.Offset)
		d.report.PES = append(d.report.PES, info)
		return
	}
	if buf[0] != 0 || buf[1] != 0 || buf[2] != 1 {
		d.addPESError(&info, "pes-start-code", "invalid PES start code",
			info.TSIndex, info.Offset)
		d.report.PES = append(d.report.PES, info)
		return
	}

	pesLen := int(buf[4])<<8 | int(buf[5])
	end := len(buf)
	if pesLen > 0 {
		want := 6 + pesLen
		if len(buf) < want {
			d.addPESError(&info, "truncated-pes", fmt.Sprintf(
				"PES declares %d bytes, only %d present", want, len(buf)),
				info.TSIndex, info.Offset)
		} else if len(buf) > want {
			d.addPESError(&info, "pes-length", fmt.Sprintf(
				"PES has %d trailing byte(s)", len(buf)-want),
				info.TSIndex, info.Offset)
			end = want
		}
	}

	if len(buf) < 9 {
		d.addPESError(&info, "truncated-pes", "PES optional header is missing",
			info.TSIndex, info.Offset)
		d.report.PES = append(d.report.PES, info)
		return
	}
	if buf[6]&0xc0 != 0x80 {
		d.addPESError(&info, "pes-header", "MPEG-2 PES marker bits are invalid",
			info.TSIndex, info.Offset)
	}

	headerLen := int(buf[8])
	headerEnd := 9 + headerLen
	info.HeaderLength = headerEnd
	if headerEnd > end || headerEnd > len(buf) {
		d.addPESError(&info, "pes-header", fmt.Sprintf(
			"PES header length %d exceeds packet", headerEnd),
			info.TSIndex, info.Offset)
		d.report.PES = append(d.report.PES, info)
		return
	}

	flags := buf[7] >> 6
	if flags == 2 || flags == 3 {
		if pts, ok := decodePTS(buf[9:headerEnd]); ok {
			info.PTS = &pts
		} else {
			d.addPESError(&info, "pes-pts", "invalid PTS field",
				info.TSIndex, info.Offset)
		}
	}

	payload := buf[headerEnd:end]
	if len(payload) == 0 {
		d.addPESError(&info, "pes-payload", "PES has no teletext payload",
			info.TSIndex, info.Offset)
		d.report.PES = append(d.report.PES, info)
		return
	}
	info.DataIdentifier = payload[0]
	if payload[0] < 0x10 || payload[0] > 0x1f {
		d.addPESError(&info, "data-identifier", fmt.Sprintf(
			"data_identifier 0x%02x is not EBU data", payload[0]),
			info.TSIndex, info.Offset)
		d.report.PES = append(d.report.PES, info)
		return
	}

	d.parseDataUnits(&info, payload[1:])
	d.report.PES = append(d.report.PES, info)
}

func (d *decoder) parseDataUnits(info *PESPacket, data []byte) {
	pos := 0
	unitNo := 0
	for pos < len(data) {
		if len(data)-pos < 2 {
			d.addPESError(info, "truncated-data-unit", fmt.Sprintf(
				"%d trailing byte(s) at end of PES", len(data)-pos),
				info.TSIndex, info.Offset)
			return
		}
		unitID := data[pos]
		unitLen := int(data[pos+1])
		pos += 2
		if unitLen > len(data)-pos {
			d.addPESError(info, "truncated-data-unit", fmt.Sprintf(
				"data unit 0x%02x declares %d bytes, only %d remain",
				unitID, unitLen, len(data)-pos),
				info.TSIndex, info.Offset)
			return
		}
		field := data[pos : pos+unitLen]
		pos += unitLen

		if unitID == dataUnitStuffing {
			continue
		}
		unitNo++
		if unitID != dataUnitNonSubtitle && unitID != dataUnitSubtitle {
			d.addPESError(info, "data-unit-id", fmt.Sprintf(
				"unsupported data_unit_id 0x%02x", unitID),
				info.TSIndex, info.Offset)
			continue
		}
		if unitLen != teletextUnitLength {
			d.addPESError(info, "data-unit-length", fmt.Sprintf(
				"teletext data unit has length %d, want %d",
				unitLen, teletextUnitLength),
				info.TSIndex, info.Offset)
			continue
		}

		line, issues := parseDataLine(*info, unitID, field)
		info.DataUnits++
		d.report.Lines = append(d.report.Lines, line)
		for _, issue := range issues {
			err := PESError{
				Kind:       "teletext-line",
				Reason:     issue.reason,
				PESIndex:   info.Index,
				PESNumber:  info.Number,
				PID:        info.PID,
				TSIndex:    info.TSIndex,
				Offset:     info.Offset,
				DataUnit:   unitNo,
				LineOffset: line.LineOffset,
			}
			info.ErrorCount++
			if info.FirstError == "" {
				info.FirstError = issue.reason
			}
			d.report.Errors = append(d.report.Errors, err)
			if d.report.FirstError == nil {
				copy := err
				d.report.FirstError = &copy
			}
		}
		if line.Magazine >= 1 && line.Magazine <= 8 {
			d.pages.apply(line)
		}
	}
}

func decodePTS(buf []byte) (uint64, bool) {
	if len(buf) < 5 {
		return 0, false
	}
	if buf[0]&0x01 == 0 || buf[2]&0x01 == 0 || buf[4]&0x01 == 0 {
		return 0, false
	}
	pts := uint64(buf[0]>>1&0x07) << 30
	pts |= uint64(buf[1]) << 22
	pts |= uint64(buf[2]>>1&0x7f) << 15
	pts |= uint64(buf[3]) << 7
	pts |= uint64(buf[4] >> 1 & 0x7f)
	return pts, true
}
