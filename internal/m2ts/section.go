package m2ts

import "encoding/binary"

// parsePAT returns the PMT PID of the first program once the section is
// complete, or ok=false when more fragments are needed.
func parsePAT(sec []byte) (uint16, bool) {
	if len(sec) < 12 || sec[0] != 0x00 {
		return 0, false
	}
	sectionLen := int(binary.BigEndian.Uint16(sec[1:3]) & 0x0FFF)
	total := 3 + sectionLen
	if len(sec) < total || sectionLen < 9 {
		return 0, false
	}
	// programs start at byte 8, each 4 bytes, CRC is last 4 bytes
	for off := 8; off+4 <= total-4; off += 4 {
		program := binary.BigEndian.Uint16(sec[off:])
		pid := binary.BigEndian.Uint16(sec[off+2:]) & 0x1FFF
		if program != 0 {
			return pid, true
		}
	}
	return 0, false
}

// parsePMT decodes a complete PMT section, or returns ok=false when more
// fragments are needed.
func parsePMT(sec []byte) (*ProgramMap, bool) {
	if len(sec) < 12 || sec[0] != 0x02 {
		return nil, false
	}
	sectionLen := int(binary.BigEndian.Uint16(sec[1:3]) & 0x0FFF)
	total := 3 + sectionLen
	if len(sec) < total || sectionLen < 13 {
		return nil, false
	}
	pm := &ProgramMap{
		ProgramNumber: binary.BigEndian.Uint16(sec[3:5]),
		PCRPID:        binary.BigEndian.Uint16(sec[8:10]) & 0x1FFF,
	}
	progInfoLen := int(binary.BigEndian.Uint16(sec[10:12]) & 0x0FFF)
	off := 12 + progInfoLen
	end := total - 4 // CRC
	for off+5 <= end {
		st := ProgramStream{
			StreamType: sec[off],
			PID:        binary.BigEndian.Uint16(sec[off+1:]) & 0x1FFF,
		}
		esInfoLen := int(binary.BigEndian.Uint16(sec[off+3:]) & 0x0FFF)
		descs := sec[off+5 : min(off+5+esInfoLen, end)]
		st.Language = iso639Language(descs)
		pm.Streams = append(pm.Streams, st)
		off += 5 + esInfoLen
	}
	return pm, true
}

// iso639Language scans a descriptor loop for tag 0x0A.
func iso639Language(descs []byte) string {
	for i := 0; i+2 <= len(descs); {
		tag, l := descs[i], int(descs[i+1])
		body := descs[i+2:]
		if len(body) < l {
			break
		}
		if tag == 0x0A && l >= 3 {
			return string(body[:3])
		}
		i += 2 + l
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
