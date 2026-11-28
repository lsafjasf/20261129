// Package teststream builds small deterministic MPEG-TS fixtures for tests.
package teststream

import (
	"encoding/binary"

	"ttxrecover"
)

const (
	teletextPID = 0x0100
	pmtPID      = 0x1000
)

// Controls mirrors the page header control bits used by the fixture builder.
type Controls struct {
	Erase          bool
	Newsflash      bool
	Subtitle       bool
	SuppressHeader bool
	Update         bool
	Interrupted    bool
	InhibitDisplay bool
	Serial         bool
	NationalOption int
}

func Header(page int, subcode uint16, controls Controls, text string, lineOffset int) []byte {
	magazine := page / 100
	units := page % 100 % 10
	tens := page % 100 / 10
	s1 := byte(subcode & 0xf)
	s2 := byte(subcode >> 4 & 0x7)
	s3 := byte(subcode >> 8 & 0xf)
	s4 := byte(subcode >> 12 & 0x3)
	nibbles := [8]byte{
		byte(units), byte(tens), s1, s2, s3, s4, 0, 0,
	}
	if controls.Erase {
		nibbles[3] |= 0x8
	}
	if controls.Newsflash {
		nibbles[5] |= 0x4
	}
	if controls.Subtitle {
		nibbles[5] |= 0x8
	}
	if controls.SuppressHeader {
		nibbles[6] |= 0x1
	}
	if controls.Update {
		nibbles[6] |= 0x2
	}
	if controls.Interrupted {
		nibbles[6] |= 0x4
	}
	if controls.InhibitDisplay {
		nibbles[6] |= 0x8
	}
	if controls.Serial {
		nibbles[7] |= 0x1
	}
	nibbles[7] |= byte(controls.NationalOption&0x7) << 1

	content := make([]byte, 40)
	for i, value := range nibbles {
		content[i] = rawHamming(value)
	}
	copyRawText(content[8:], text)
	return unit(0x03, magazine, 0, lineOffset, content)
}

func Row(magazine, packet, lineOffset int, text string) []byte {
	content := make([]byte, 40)
	copyRawText(content, text)
	return unit(0x03, magazine, packet, lineOffset, content)
}

func Stuffing(length int) []byte {
	field := make([]byte, length)
	result := []byte{0xff, byte(length)}
	return append(result, field...)
}

func unit(unitID byte, magazine, packet, lineOffset int, content []byte) []byte {
	field := make([]byte, 44)
	field[0] = 0x20 | byte(lineOffset&0x1f)
	field[1] = 0xe4
	addressA := byte(magazine & 0x7)
	if packet >= 16 {
		addressA |= 0x8
	}
	addressB := byte(packet & 0xf)
	field[2] = rawHamming(addressA)
	field[3] = rawHamming(addressB)
	copy(field[4:], content)
	return append([]byte{unitID, 44}, field...)
}

func rawHamming(value byte) byte {
	return teletext.ReverseBits8(teletext.Hamming84Encode(value))
}

func copyRawText(dst []byte, text string) {
	for i := range dst {
		var value byte = 0x20
		if i < len(text) {
			value = text[i]
		}
		dst[i] = teletext.ReverseBits8(teletext.OddParityEncode(value))
	}
}

func makePES(pts uint64, units ...[]byte) []byte {
	payload := []byte{0x10}
	for _, u := range units {
		payload = append(payload, u...)
	}
	header := make([]byte, 45)
	header[0], header[1], header[2], header[3] = 0, 0, 1, 0xbd
	header[6] = 0x80
	header[7] = 0x80
	header[8] = 0x24
	copy(header[9:14], encodePTS(pts))
	for i := 14; i < len(header); i++ {
		header[i] = 0xff
	}
	pes := append(header, payload...)
	binary.BigEndian.PutUint16(pes[4:6], uint16(len(pes)-6))
	return pes
}

func encodePTS(pts uint64) []byte {
	return []byte{
		0x21 | byte(pts>>30&0x7)<<1,
		byte(pts >> 22),
		byte(pts>>15&0x7f)<<1 | 1,
		byte(pts >> 7),
		byte(pts&0x7f)<<1 | 1,
	}
}
