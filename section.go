package psipmap

import (
	"encoding/binary"
	"fmt"
)

type sectionHeader struct {
	TableID       uint8
	Extension     uint16
	Version       uint8
	CurrentNext   bool
	SectionNumber uint8
	LastSection   uint8
	Payload       []byte
}

func parseSectionHeader(section []byte) (sectionHeader, error) {
	var h sectionHeader
	if len(section) < 12 {
		return h, fmt.Errorf("section too short: %d bytes", len(section))
	}
	if section[0] == 0xFF {
		return h, fmt.Errorf("stuffing section")
	}
	sectionLength := int(section[1]&0x0F)<<8 | int(section[2])
	total := 3 + sectionLength
	if total != len(section) {
		return h, fmt.Errorf("section_length says %d bytes, got %d", total, len(section))
	}
	if sectionLength < 9 {
		return h, fmt.Errorf("section_length too small: %d", sectionLength)
	}
	if section[1]&0x80 == 0 {
		return h, fmt.Errorf("short/private section is not supported")
	}
	h.TableID = section[0]
	h.Extension = binary.BigEndian.Uint16(section[3:5])
	h.Version = (section[5] >> 1) & 0x1F
	h.CurrentNext = section[5]&1 != 0
	h.SectionNumber = section[6]
	h.LastSection = section[7]
	h.Payload = section[8 : len(section)-4]
	if int(h.LastSection) >= int(h.SectionNumber) {
		// Normal case.
	} else {
		return h, fmt.Errorf("section_number %d exceeds last_section_number %d", h.SectionNumber, h.LastSection)
	}
	return h, nil
}

// crc32MPEG implements the MPEG-2 CRC-32 (polynomial 0x04C11DB7, init and
// final XOR 0xFFFFFFFF). A complete valid section has remainder 0.
func crc32MPEG(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, b := range data {
		crc ^= uint32(b) << 24
		for i := 0; i < 8; i++ {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

type descriptor struct {
	Tag     uint8
	Payload []byte
}

func parseDescriptors(data []byte) ([]descriptor, error) {
	var result []descriptor
	for len(data) > 0 {
		if len(data) < 2 {
			return result, fmt.Errorf("truncated descriptor header")
		}
		length := int(data[1])
		if len(data) < 2+length {
			return result, fmt.Errorf("descriptor 0x%02x length %d exceeds %d remaining bytes", data[0], length, len(data)-2)
		}
		result = append(result, descriptor{Tag: data[0], Payload: data[2 : 2+length]})
		data = data[2+length:]
	}
	return result, nil
}

func descriptorListWithLength(data []byte, lengthBits int) ([]descriptor, []byte, error) {
	if lengthBits <= 0 || lengthBits > 16 {
		return nil, data, fmt.Errorf("invalid descriptor length width %d", lengthBits)
	}
	if len(data) < 2 {
		return nil, data, fmt.Errorf("truncated descriptor length")
	}
	length := int(data[0])<<8 | int(data[1])
	mask := (1 << lengthBits) - 1
	length &= mask
	if len(data) < 2+length {
		return nil, data, fmt.Errorf("descriptor list length %d exceeds %d remaining bytes", length, len(data)-2)
	}
	descs, err := parseDescriptors(data[2 : 2+length])
	return descs, data[2+length:], err
}
