// Package rist models the small slice of the RIST Simple Profile wire
// protocol needed by this simulation: RTP media packets carrying the
// RIST header extension retransmission bit, and RTCP generic NACK
// (RFC 4585) feedback packets.
package rist

import (
	"encoding/binary"
	"errors"
)

const (
	RTPPort  = 5000
	RTCPPort = 5001

	// PayloadTypeRTP marks dynamic RIST media RTP packets.
	PayloadTypeRTP = 96
	// PayloadTypeNACK is the RTCP transport-layer feedback value (RFC 4585).
	PayloadTypeNACK = 201

	// ExtProfileOneByte is the RFC 5285 one-byte header extension marker.
	ExtProfileOneByte = 0xBEDE
	// ExtIDRetrans is the local identifier of the RIST header extension.
	ExtIDRetrans = 1
	// retransBit is the R (retransmission) bit inside the extension data.
	retransBit = 1 << 3
)

var (
	errTruncated = errors.New("truncated RIST packet")
	errNotRTP    = errors.New("not an RTP/RTCP packet")
)

// RTPPacket is a media packet observed at the receiver.
type RTPPacket struct {
	SSRC     uint32
	Sequence uint16
	Retrans  bool
	Payload  []byte
}

// NACK is one RTCP generic NACK feedback message. PID sequences are
// expanded from the BMP bitmask into individual entries.
type NACK struct {
	SSRC uint32
	PIDs []uint16
}

// BuildRTP serializes an RTP packet with one RIST header extension word.
func BuildRTP(p RTPPacket) []byte {
	extData := byte(ExtIDRetrans) << 4 // extension ID in the high nibble
	if p.Retrans {
		extData |= retransBit
	}

	buf := make([]byte, 12+4+4+len(p.Payload))
	buf[0] = 2 << 6  // version 2
	buf[0] |= 1 << 4 // extension bit
	buf[1] = PayloadTypeRTP
	binary.BigEndian.PutUint16(buf[2:], p.Sequence)
	binary.BigEndian.PutUint32(buf[4:], 0) // timestamp, unused here
	binary.BigEndian.PutUint32(buf[8:], p.SSRC)
	binary.BigEndian.PutUint16(buf[12:], ExtProfileOneByte)
	binary.BigEndian.PutUint16(buf[14:], 1) // one 32-bit extension word
	buf[16] = extData
	copy(buf[20:], p.Payload)
	return buf
}

// BuildNACK serializes one generic NACK with a single PID per message.
func BuildNACK(n NACK) []byte {
	buf := make([]byte, 16+4*len(n.PIDs))
	buf[0] = 2 << 6
	buf[1] = 1 // FMT: generic NACK
	buf[2] = PayloadTypeNACK
	buf[3] = byte(len(buf)/4 - 1)               // length: 32-bit words minus one
	binary.BigEndian.PutUint32(buf[4:], n.SSRC) // media SSRC
	// sender SSRC field is zero for receiver-generated feedback
	for i, pid := range n.PIDs {
		off := 16 + 4*i
		binary.BigEndian.PutUint16(buf[off:], pid)
		binary.BigEndian.PutUint16(buf[off+2:], 0) // BLP
	}
	return buf
}

// ParseRTP decodes an RTP packet produced by BuildRTP.
func ParseRTP(b []byte) (RTPPacket, error) {
	if len(b) < 20 || b[0]>>6 != 2 || int(b[1]&0x7f) != PayloadTypeRTP {
		return RTPPacket{}, errNotRTP
	}
	pkt := RTPPacket{
		Sequence: binary.BigEndian.Uint16(b[2:]),
		SSRC:     binary.BigEndian.Uint32(b[8:]),
	}
	cc := int(b[0] & 0x0f)
	off := 12 + 4*cc
	if b[0]&(1<<4) != 0 {
		if len(b) < off+4 || binary.BigEndian.Uint16(b[off:]) != ExtProfileOneByte {
			return RTPPacket{}, errTruncated
		}
		words := int(binary.BigEndian.Uint16(b[off+2:]))
		extEnd := off + 4 + 4*words
		if len(b) < extEnd {
			return RTPPacket{}, errTruncated
		}
		for pos := off + 4; pos < extEnd; pos += 4 {
			id := b[pos] >> 4
			if id == ExtIDRetrans {
				pkt.Retrans = b[pos]&retransBit != 0
			}
		}
		off = extEnd
	}
	pkt.Payload = b[off:]
	return pkt, nil
}

// ParseNACK decodes a generic NACK and expands every BMP bit.
func ParseNACK(b []byte) (NACK, error) {
	if len(b) < 16 || b[0]>>6 != 2 || int(b[2]) != PayloadTypeNACK {
		return NACK{}, errNotRTP
	}
	n := NACK{SSRC: binary.BigEndian.Uint32(b[4:])}
	for off := 16; off+4 <= len(b); off += 4 {
		pid := binary.BigEndian.Uint16(b[off:])
		blp := binary.BigEndian.Uint16(b[off+2:])
		n.PIDs = append(n.PIDs, pid)
		for bit := 0; bit < 16; bit++ {
			if blp&(1<<bit) != 0 {
				n.PIDs = append(n.PIDs, uint16(int(pid)+bit+1))
			}
		}
	}
	return n, nil
}
