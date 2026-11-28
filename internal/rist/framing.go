package rist

import (
	"encoding/binary"
	"errors"
)

const (
	etherTypeIPv4 = 0x0800
	protoUDP      = 17
	udpHeaderLen  = 8
	ipHeaderLen   = 20
	ethHeaderLen  = 14
)

var errFrame = errors.New("malformed Ethernet/IP/UDP frame")

func ipChecksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func udpChecksum(srcIP, dstIP [4]byte, udp []byte) uint16 {
	pseudo := make([]byte, 12)
	copy(pseudo[0:4], srcIP[:])
	copy(pseudo[4:8], dstIP[:])
	pseudo[8] = 0
	pseudo[9] = protoUDP
	binary.BigEndian.PutUint16(pseudo[10:], uint16(len(udp)))
	var sum uint32
	for _, chunk := range [][]byte{pseudo, udp} {
		for i := 0; i+1 < len(chunk); i += 2 {
			sum += uint32(binary.BigEndian.Uint16(chunk[i:]))
		}
		if len(chunk)%2 == 1 {
			sum += uint32(chunk[len(chunk)-1]) << 8
		}
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	if sum == 0 {
		return 0xffff
	}
	return ^uint16(sum)
}

// FrameUDP wraps payload in UDP/IPv4/Ethernet using fixed host addresses.
func FrameUDP(srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte) []byte {
	frame := make([]byte, ethHeaderLen+ipHeaderLen+udpHeaderLen+len(payload))
	// Ethernet: multicast-like destination, protocol type IPv4.
	frame[0], frame[1], frame[2], frame[3], frame[4], frame[5] = 0x01, 0, 0x5e, 0, 0, 1
	frame[6], frame[7], frame[8], frame[9], frame[10], frame[11] = 0x02, 0, 0, 0, 0, 2
	binary.BigEndian.PutUint16(frame[12:], etherTypeIPv4)

	ip := frame[ethHeaderLen : ethHeaderLen+ipHeaderLen]
	ip[0] = 0x45
	ip[1] = 0
	totalLen := ipHeaderLen + udpHeaderLen + len(payload)
	binary.BigEndian.PutUint16(ip[2:], uint16(totalLen))
	binary.BigEndian.PutUint16(ip[4:], 0) // identification
	ip[8] = 64                            // TTL
	ip[9] = protoUDP
	copy(ip[12:16], srcIP[:])
	copy(ip[16:20], dstIP[:])
	binary.BigEndian.PutUint16(ip[10:], ipChecksum(ip))

	udp := frame[ethHeaderLen+ipHeaderLen:]
	binary.BigEndian.PutUint16(udp[0:], srcPort)
	binary.BigEndian.PutUint16(udp[2:], dstPort)
	binary.BigEndian.PutUint16(udp[4:], uint16(udpHeaderLen+len(payload)))
	copy(udp[8:], payload)
	binary.BigEndian.PutUint16(udp[6:], udpChecksum(srcIP, dstIP, udp))
	return frame
}

// Datagram is a demultiplexed UDP payload plus the RIST receiver port.
type Datagram struct {
	DstPort uint16
	Payload []byte
}

// ParseFrame extracts the UDP payload from an Ethernet frame.
func ParseFrame(frame []byte) (Datagram, error) {
	if len(frame) < ethHeaderLen+ipHeaderLen+udpHeaderLen {
		return Datagram{}, errFrame
	}
	if binary.BigEndian.Uint16(frame[12:]) != etherTypeIPv4 {
		return Datagram{}, errFrame
	}
	ip := frame[ethHeaderLen:]
	if ip[0]>>4 != 4 || ip[9] != protoUDP {
		return Datagram{}, errFrame
	}
	ihl := int(ip[0]&0x0f) * 4
	if ihl < ipHeaderLen || len(frame) < ethHeaderLen+ihl+udpHeaderLen {
		return Datagram{}, errFrame
	}
	udp := ip[ihl:]
	dst := binary.BigEndian.Uint16(udp[2:])
	ul := int(binary.BigEndian.Uint16(udp[4:])) - udpHeaderLen
	if ul < 0 || ethHeaderLen+ihl+udpHeaderLen+ul > len(frame) {
		return Datagram{}, errFrame
	}
	return Datagram{
		DstPort: dst,
		Payload: append([]byte(nil), udp[udpHeaderLen:udpHeaderLen+ul]...),
	}, nil
}
