package psipmap

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

type serviceLocationEntry struct {
	StreamType uint8
	PID        uint16
	Language   string
}

type serviceLocation struct {
	PCRPID  uint16
	Entries []serviceLocationEntry
}

type vctChannel struct {
	ShortName        string
	Major            uint16
	Minor            uint16
	ModulationMode   uint8
	Carrier          uint32
	ChannelTSID      uint16
	ProgramNumber    uint16
	ETMLocation      uint8
	AccessControlled bool
	Hidden           bool
	HideGuide        bool
	ServiceType      uint8
	SourceID         uint16
	Descriptors      []descriptor
	ServiceLocations []serviceLocation
}

type vctSection struct {
	TransportStreamID uint16
	ProtocolVersion   uint8
	Channels          []vctChannel
	Descriptors       []descriptor
}

func parseVCT(h sectionHeader) (*vctSection, error) {
	if h.TableID != 0xC8 && h.TableID != 0xC9 {
		return nil, fmt.Errorf("VCT parser got table_id 0x%02x", h.TableID)
	}
	payload := h.Payload
	if len(payload) < 2 {
		return nil, fmt.Errorf("VCT payload too short")
	}
	vct := &vctSection{
		TransportStreamID: h.Extension,
		ProtocolVersion:   payload[0],
	}
	numChannels := int(payload[1])
	offset := 2
	for index := 0; index < numChannels; index++ {
		if len(payload)-offset < 32 {
			return nil, fmt.Errorf("VCT channel %d fixed fields exceed payload", index)
		}
		fixed := payload[offset : offset+32]
		r := newBitReader(fixed)
		nameBytes, err := r.readBytes(14)
		if err != nil {
			return nil, err
		}
		shortName := decodeShortName(nameBytes)
		if err := r.skip(4); err != nil { // reserved
			return nil, err
		}
		major, err := r.read(10)
		if err != nil {
			return nil, err
		}
		minor, err := r.read(10)
		if err != nil {
			return nil, err
		}
		modulation, err := r.read(8)
		if err != nil {
			return nil, err
		}
		carrier, err := r.read(32)
		if err != nil {
			return nil, err
		}
		channelTSID, err := r.read(16)
		if err != nil {
			return nil, err
		}
		program, err := r.read(16)
		if err != nil {
			return nil, err
		}
		etm, err := r.read(2)
		if err != nil {
			return nil, err
		}
		access, err := r.read(1)
		if err != nil {
			return nil, err
		}
		hidden, err := r.read(1)
		if err != nil {
			return nil, err
		}
		if err := r.skip(2); err != nil { // reserved
			return nil, err
		}
		hideGuide, err := r.read(1)
		if err != nil {
			return nil, err
		}
		if err := r.skip(3); err != nil { // reserved
			return nil, err
		}
		serviceType, err := r.read(6)
		if err != nil {
			return nil, err
		}
		sourceID, err := r.read(16)
		if err != nil {
			return nil, err
		}
		if err := r.skip(6); err != nil { // reserved before descriptor length
			return nil, err
		}
		descLength, err := r.read(10)
		if err != nil {
			return nil, err
		}

		offset += 32
		if len(payload)-offset < int(descLength) {
			return nil, fmt.Errorf("VCT channel %d descriptor length %d exceeds payload", index, descLength)
		}
		descs, err := parseDescriptors(payload[offset : offset+int(descLength)])
		if err != nil {
			return nil, fmt.Errorf("VCT channel %d descriptors: %w", index, err)
		}
		offset += int(descLength)

		channel := vctChannel{
			ShortName:        shortName,
			Major:            uint16(major),
			Minor:            uint16(minor),
			ModulationMode:   uint8(modulation),
			Carrier:          uint32(carrier),
			ChannelTSID:      uint16(channelTSID),
			ProgramNumber:    uint16(program),
			ETMLocation:      uint8(etm),
			AccessControlled: access != 0,
			Hidden:           hidden != 0,
			HideGuide:        hideGuide != 0,
			ServiceType:      uint8(serviceType),
			SourceID:         uint16(sourceID),
			Descriptors:      descs,
			ServiceLocations: extractServiceLocations(descs),
		}
		vct.Channels = append(vct.Channels, channel)
	}

	if len(payload)-offset < 2 {
		return nil, fmt.Errorf("VCT section lacks additional_descriptors_length")
	}
	additionalLength := int(payload[offset]&0x03)<<8 | int(payload[offset+1])
	offset += 2
	if len(payload)-offset < additionalLength {
		return nil, fmt.Errorf("VCT additional_descriptors_length exceeds payload")
	}
	descs, err := parseDescriptors(payload[offset : offset+additionalLength])
	if err != nil {
		return nil, fmt.Errorf("VCT additional descriptors: %w", err)
	}
	vct.Descriptors = descs
	offset += additionalLength
	if offset != len(payload) {
		return nil, fmt.Errorf("VCT has %d unconsumed payload bytes", len(payload)-offset)
	}
	return vct, nil
}

func decodeShortName(data []byte) string {
	if len(data)%2 != 0 {
		return strings.TrimSpace(string(data))
	}
	codeUnits := make([]uint16, 0, len(data)/2)
	for i := 0; i < len(data); i += 2 {
		codeUnits = append(codeUnits, binary.BigEndian.Uint16(data[i:i+2]))
	}
	for len(codeUnits) > 0 && codeUnits[len(codeUnits)-1] == 0 {
		codeUnits = codeUnits[:len(codeUnits)-1]
	}
	return strings.TrimSpace(string(utf16.Decode(codeUnits)))
}

func extractServiceLocations(descs []descriptor) []serviceLocation {
	var result []serviceLocation
	for _, desc := range descs {
		if desc.Tag != 0xA1 {
			continue
		}
		payload := desc.Payload
		if len(payload) < 3 {
			continue
		}
		loc := serviceLocation{
			PCRPID: uint16(payload[0]&0x1F)<<8 | uint16(payload[1]),
		}
		count := int(payload[2])
		offset := 3
		for i := 0; i < count && offset+6 <= len(payload); i++ {
			loc.Entries = append(loc.Entries, serviceLocationEntry{
				StreamType: payload[offset],
				PID:        uint16(payload[offset+1]&0x1F)<<8 | uint16(payload[offset+2]),
				Language:   normalizeLanguage(string(payload[offset+3 : offset+6])),
			})
			offset += 6
		}
		result = append(result, loc)
	}
	return result
}
