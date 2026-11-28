package psipmap

import (
	"fmt"
	"strings"
)

type languageRef struct {
	Code       string
	Role       string
	Descriptor uint8
	AudioType  *uint8
}

type elementaryStream struct {
	StreamType  uint8
	PID         uint16
	Descriptors []descriptor
	Languages   []languageRef
	Audio       bool
}

type pmtSection struct {
	ProgramNumber uint16
	PCRPID        uint16
	Descriptors   []descriptor
	Streams       []elementaryStream
}

func parsePMT(h sectionHeader) (*pmtSection, error) {
	if h.TableID != 0x02 {
		return nil, fmt.Errorf("PMT parser got table_id 0x%02x", h.TableID)
	}
	payload := h.Payload
	if len(payload) < 4 {
		return nil, fmt.Errorf("PMT payload too short")
	}
	pmt := &pmtSection{
		ProgramNumber: h.Extension,
		PCRPID:        uint16(payload[0]&0x1F)<<8 | uint16(payload[1]),
	}
	programInfoLength := int(payload[2]&0x0F)<<8 | int(payload[3])
	if len(payload) < 4+programInfoLength {
		return nil, fmt.Errorf("PMT program_info_length exceeds payload")
	}
	descs, err := parseDescriptors(payload[4 : 4+programInfoLength])
	if err != nil {
		return nil, fmt.Errorf("PMT program descriptors: %w", err)
	}
	pmt.Descriptors = descs
	rest := payload[4+programInfoLength:]

	for len(rest) > 0 {
		if len(rest) < 5 {
			return nil, fmt.Errorf("truncated PMT elementary stream header")
		}
		streamType := rest[0]
		pid := uint16(rest[1]&0x1F)<<8 | uint16(rest[2])
		infoLength := int(rest[3]&0x0F)<<8 | int(rest[4])
		if len(rest) < 5+infoLength {
			return nil, fmt.Errorf("PMT ES_info_length %d exceeds payload", infoLength)
		}
		esDescs, err := parseDescriptors(rest[5 : 5+infoLength])
		if err != nil {
			return nil, fmt.Errorf("PMT ES 0x%04x descriptors: %w", pid, err)
		}
		languages := extractLanguages(esDescs)
		es := elementaryStream{
			StreamType:  streamType,
			PID:         pid,
			Descriptors: esDescs,
			Languages:   languages,
			Audio:       isAudioStreamType(streamType) || len(languages) > 0,
		}
		pmt.Streams = append(pmt.Streams, es)
		rest = rest[5+infoLength:]
	}
	return pmt, nil
}

func isAudioStreamType(streamType uint8) bool {
	switch streamType {
	case 0x03, 0x04, 0x0F, 0x11, 0x1C, 0x81, 0x82, 0x85, 0x86, 0x87, 0x8A, 0xAC, 0xAD:
		return true
	default:
		return false
	}
}

func normalizeLanguage(code string) string {
	code = strings.TrimSpace(strings.ReplaceAll(code, "\x00", ""))
	if code == "" || code == "000" {
		return ""
	}
	return strings.ToLower(code)
}

func extractLanguages(descs []descriptor) []languageRef {
	var refs []languageRef
	for _, desc := range descs {
		switch desc.Tag {
		case 0x0A:
			for offset := 0; offset+3 <= len(desc.Payload); offset += 4 {
				code := normalizeLanguage(string(desc.Payload[offset : offset+3]))
				if code == "" {
					continue
				}
				var audioType *uint8
				if offset+3 < len(desc.Payload) {
					value := desc.Payload[offset+3]
					audioType = &value
				}
				refs = append(refs, languageRef{
					Code:       code,
					Role:       "iso639",
					Descriptor: desc.Tag,
					AudioType:  audioType,
				})
			}
		case 0x81:
			for _, item := range ac3Languages(desc.Payload) {
				item.Descriptor = desc.Tag
				refs = append(refs, item)
			}
		case 0xCC:
			for _, item := range eac3Languages(desc.Payload) {
				item.Descriptor = desc.Tag
				refs = append(refs, item)
			}
		}
	}
	return refs
}
