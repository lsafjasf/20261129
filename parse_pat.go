package psipmap

import (
	"fmt"
)

type patProgram struct {
	Number uint16
	PID    uint16
}

type patSection struct {
	TransportStreamID uint16
	Programs          []patProgram
}

func parsePAT(h sectionHeader) (*patSection, error) {
	if h.TableID != 0x00 {
		return nil, fmt.Errorf("PAT parser got table_id 0x%02x", h.TableID)
	}
	if len(h.Payload)%4 != 0 {
		return nil, fmt.Errorf("PAT payload has %d bytes, expected a multiple of 4", len(h.Payload))
	}
	pat := &patSection{TransportStreamID: h.Extension}
	for offset := 0; offset < len(h.Payload); offset += 4 {
		program := uint16(h.Payload[offset])<<8 | uint16(h.Payload[offset+1])
		pid := uint16(h.Payload[offset+2]&0x1F)<<8 | uint16(h.Payload[offset+3])
		pat.Programs = append(pat.Programs, patProgram{Number: program, PID: pid})
	}
	return pat, nil
}
