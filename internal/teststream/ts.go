package teststream

import "encoding/binary"

// Clean returns a stream containing rolling subtitle updates and independent
// page/subpage state. One Teletext data unit is deliberately split inside a
// teletext data unit across two TS packets.
func Clean() []byte {
	pes1 := makePES(90000,
		Stuffing(1),
		Header(888, 0x001, Controls{
			Erase: true, Subtitle: true, SuppressHeader: true, Update: true,
		}, "SUBTITLE PAGE", 7),
		Row(8, 22, 8, "HELLO"),
		Row(8, 23, 9, "WORLD"),
		Row(8, 24, 10, "FIRST"),
	)
	pes2 := makePES(180000,
		Header(888, 0x001, Controls{Subtitle: true, Update: true}, "SUBTITLE PAGE", 7),
		Row(8, 22, 8, "HELLO"),
		Row(8, 23, 9, "AGAIN"),
		Header(889, 0x001, Controls{Erase: true, Subtitle: true}, "PAGE 889", 7),
		Row(8, 1, 7, "DUAL"),
		Header(888, 0x002, Controls{
			Erase: true, Subtitle: true, InhibitDisplay: true,
		}, "HIDDEN PAGE", 7),
		Row(8, 2, 8, "SECRET"),
		Header(890, 0x001, Controls{Erase: true, Subtitle: true}, "PAGE 890", 7),
		Row(8, 1, 7, "OLD"),
	)
	pes3 := makePES(270000,
		Header(888, 0x001, Controls{Subtitle: true, Update: true}, "SUBTITLE PAGE", 7),
		Row(8, 24, 10, "RESET"),
		Header(890, 0x001, Controls{Erase: true, Subtitle: true}, "PAGE 890", 7),
		Row(8, 1, 7, "NEW"),
	)
	var out []byte
	out = append(out, psiPacket(0x0000, patSection())...)
	out = append(out, psiPacket(pmtPID, pmtSection())...)
	out = append(out, packetize(pes1, 0)...)
	out = append(out, packetize(pes2, 2)...)
	out = append(out, packetize(pes3, 5)...)
	return out
}

// FirstBad returns a stream where PES 3 is truncated inside a data unit and
// PES 4 is valid. FirstError must point at PES 3.
func FirstBad() []byte {
	pes1 := makePES(90000,
		Header(888, 0x001, Controls{Erase: true, Subtitle: true}, "SUBTITLE PAGE", 7),
		Row(8, 23, 8, "GOOD"),
	)
	pes2 := makePES(180000,
		Header(888, 0x001, Controls{Subtitle: true}, "SUBTITLE PAGE", 7),
		Row(8, 24, 9, "RECOVERED"),
	)
	badPayload := []byte{0x10, 0x03, 44, 0x27, 0xe4, 0x01, 0x02, 0x03, 0x04}
	pes3 := makeRawPES(270000, badPayload)
	pes4 := makePES(360000,
		Header(888, 0x001, Controls{Subtitle: true}, "SUBTITLE PAGE", 7),
		Row(8, 24, 9, "AFTER BAD"),
	)
	var out []byte
	out = append(out, packetize(pes1, 0)...)
	out = append(out, packetize(pes2, 1)...)
	out = append(out, packetize(pes3, 2)...)
	out = append(out, packetize(pes4, 3)...)
	return out
}

func makeRawPES(pts uint64, payload []byte) []byte {
	header := make([]byte, 45)
	header[0], header[1], header[2], header[3] = 0, 0, 1, 0xbd
	header[6], header[7], header[8] = 0x80, 0x80, 0x24
	copy(header[9:14], encodePTS(pts))
	for i := 14; i < len(header); i++ {
		header[i] = 0xff
	}
	pes := append(header, payload...)
	binary.BigEndian.PutUint16(pes[4:6], uint16(len(pes)-6))
	return pes
}

func packetize(pes []byte, firstCC byte) []byte {
	var packets []byte
	cc := firstCC
	for first := true; len(pes) > 0; first = false {
		payloadLen := len(pes)
		if payloadLen > 184 {
			payloadLen = 184
		}
		packet := make([]byte, 188)
		packet[0] = 0x47
		packet[1] = byte(teletextPID >> 8)
		if first {
			packet[1] |= 0x40
		}
		packet[2] = byte(teletextPID & 0xff)
		if payloadLen == 184 {
			packet[3] = 0x10 | cc
			copy(packet[4:], pes[:payloadLen])
		} else {
			packet[3] = 0x30 | cc
			afLen := 183 - payloadLen
			packet[4] = byte(afLen)
			if afLen > 0 {
				packet[5] = 0
				for i := 6; i < 5+afLen; i++ {
					packet[i] = 0xff
				}
			}
			copy(packet[5+afLen:], pes[:payloadLen])
		}
		packets = append(packets, packet...)
		pes = pes[payloadLen:]
		cc = (cc + 1) & 0x0f
	}
	return packets
}

func psiPacket(pid uint16, section []byte) []byte {
	packet := make([]byte, 188)
	packet[0] = 0x47
	packet[1] = 0x40 | byte(pid>>8)
	packet[2] = byte(pid)
	packet[3] = 0x10
	packet[4] = 0
	copy(packet[5:], section)
	for i := 5 + len(section); i < len(packet); i++ {
		packet[i] = 0xff
	}
	return packet
}

func patSection() []byte {
	section := []byte{
		0x00, 0x00, 0xb0, 0x0d,
		0x00, 0x01, 0xc1, 0x00, 0x00,
		0x00, 0x01, byte(0xe0 | (pmtPID>>8)&0x1f), byte(pmtPID & 0xff),
	}
	return withCRC(section)
}

func pmtSection() []byte {
	descriptor := []byte{0x56, 0x05, 'e', 'n', 'g', 0x02, 0x08, 0x88}
	section := []byte{
		0x02, 0x00, 0xb0, 0x00,
		0x00, 0x01, 0xc1, 0x00, 0x00,
		byte(0xe0 | (teletextPID>>8)&0x1f), byte(teletextPID & 0xff),
		0xf0, 0x00,
		0x06, byte(0xe0 | (teletextPID>>8)&0x1f), byte(teletextPID & 0xff),
		0xf0, byte(len(descriptor)),
	}
	section = append(section, descriptor...)
	section[2] = 0xb0 | byte((len(section)+4)>>8&0x0f)
	section[3] = byte(len(section) + 4)
	return withCRC(section)
}

func withCRC(section []byte) []byte {
	crc := uint32(0xffffffff)
	for _, value := range section {
		crc ^= uint32(value) << 24
		for i := 0; i < 8; i++ {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
	}
	result := append([]byte(nil), section...)
	result = binary.BigEndian.AppendUint32(result, crc)
	return result
}
