// Package m2ts extracts the program map (real PIDs and languages) from
// a Blu-ray BDAV MPEG-TS clip (.m2ts, 192-byte packets).
package m2ts

import (
	"errors"
	"fmt"
	"io"
)

const (
	packetSize   = 192 // 4-byte TP_extra_header + 188-byte TS packet
	tsPacketSize = 188
	syncByte     = 0x47
	maxPackets   = 1 << 20 // safety bound while scanning for PAT/PMT
)

// ProgramStream is one elementary stream row of the PMT.
type ProgramStream struct {
	PID        uint16
	StreamType byte
	Language   string // from ISO 639 language descriptor, may be ""
}

// ProgramMap is the parsed PMT of a clip.
type ProgramMap struct {
	ProgramNumber uint16
	PCRPID        uint16
	Streams       []ProgramStream
}

// HasPID reports whether pid appears in the program map.
func (pm *ProgramMap) HasPID(pid uint16) bool {
	for _, s := range pm.Streams {
		if s.PID == pid {
			return true
		}
	}
	return false
}

// LanguageFor returns the PMT-declared language for a PID, if any.
func (pm *ProgramMap) LanguageFor(pid uint16) (string, bool) {
	for _, s := range pm.Streams {
		if s.PID == pid {
			return s.Language, true
		}
	}
	return "", false
}

// ParseProgramMap scans a BDAV stream for PAT then PMT and returns the
// first complete program map.
func ParseProgramMap(r io.Reader) (*ProgramMap, error) {
	pmtPID := int64(-1)
	patSection, pmtSection := []byte{}, []byte{}
	buf := make([]byte, packetSize)
	for i := 0; i < maxPackets; i++ {
		if _, err := io.ReadFull(r, buf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, err
		}
		ts := buf[4:]
		if ts[0] != syncByte {
			return nil, fmt.Errorf("m2ts: lost sync at packet %d", i)
		}
		pid := uint16(ts[1]&0x1F)<<8 | uint16(ts[2])
		payloadStart := ts[1]&0x40 != 0
		adaptation := (ts[3] >> 4) & 0x03
		off := 4
		if adaptation == 0 || adaptation == 2 {
			continue // no payload
		}
		if adaptation == 3 {
			off += 1 + int(ts[4]) // skip adaptation field
		}
		if off >= tsPacketSize {
			continue
		}
		payload := ts[off:]

		switch {
		case pid == 0 && pmtPID < 0:
			sec := sectionBytes(payload, payloadStart)
			if sec == nil {
				continue
			}
			patSection = append(patSection, sec...)
			if p, ok := parsePAT(patSection); ok {
				pmtPID = int64(p)
			}
		case pmtPID >= 0 && pid == uint16(pmtPID):
			sec := sectionBytes(payload, payloadStart)
			if sec == nil {
				continue
			}
			pmtSection = append(pmtSection, sec...)
			if pm, ok := parsePMT(pmtSection); ok {
				return pm, nil
			}
		}
	}
	return nil, fmt.Errorf("m2ts: no complete PMT found (pmtPID=%d)", pmtPID)
}

// sectionBytes strips the pointer field on payload-unit-start packets and
// returns the section fragment. Returns nil for pure-stuffing payloads.
func sectionBytes(payload []byte, payloadStart bool) []byte {
	if payloadStart {
		if len(payload) == 0 {
			return nil
		}
		pointer := int(payload[0])
		if 1+pointer >= len(payload) {
			return nil
		}
		return payload[1+pointer:]
	}
	return payload
}
