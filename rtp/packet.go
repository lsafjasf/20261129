// Package rtp provides a minimal RFC 3550 RTP packet parser.
package rtp

import "errors"

// Header length bounds in bytes.
const (
	minHeaderLen = 12
	maxCSRC      = 15
)

// Common parse errors.
var (
	ErrEmptyPacket  = errors.New("rtp: packet is empty")
	ErrBadVersion   = errors.New("rtp: unsupported RTP version")
	ErrTruncated    = errors.New("rtp: truncated packet")
	ErrBadPadding   = errors.New("rtp: padding length exceeds packet size")
	ErrBadExtension = errors.New("rtp: truncated header extension")
	ErrPayloadType  = errors.New("rtp: payload type out of range")
)

// Packet is a parsed RTP packet. The Raw field retains the original datagram;
// all other fields reference slices of Raw, so Raw must not be modified while
// the packet is in use.
type Packet struct {
	Version        uint8
	Padding        bool
	Extension      bool
	Marker         bool
	PayloadType    uint8
	SequenceNumber uint16
	Timestamp      uint32
	SSRC           uint32
	CSRC           []uint32

	// ExtensionProfile and ExtensionHeader are present only when Extension is true.
	ExtensionProfile uint16
	ExtensionHeader  []byte

	// Payload excludes the RTP header, CSRC list, extension and any padding.
	Payload []byte
	// PaddingLen is the number of padding bytes removed from Payload.
	PaddingLen uint8

	Raw []byte
}

// Parse decodes an RTP datagram. It returns a packet whose slices alias the
// input buffer; callers that need to retain data beyond buffer reuse must copy.
func Parse(buf []byte) (*Packet, error) {
	if len(buf) == 0 {
		return nil, ErrEmptyPacket
	}
	if len(buf) < minHeaderLen {
		return nil, ErrTruncated
	}

	p := &Packet{Raw: buf}
	first := buf[0]
	p.Version = first >> 6
	if p.Version != 2 {
		return nil, ErrBadVersion
	}
	p.Padding = first&0x20 != 0
	p.Extension = first&0x10 != 0
	csrcCount := first & 0x0f

	second := buf[1]
	p.Marker = second&0x80 != 0
	p.PayloadType = second & 0x7f

	p.SequenceNumber = uint16(buf[2])<<8 | uint16(buf[3])
	p.Timestamp = uint32(buf[4])<<24 | uint32(buf[5])<<16 |
		uint32(buf[6])<<8 | uint32(buf[7])
	p.SSRC = uint32(buf[8])<<24 | uint32(buf[9])<<16 |
		uint32(buf[10])<<8 | uint32(buf[11])

	offset := minHeaderLen
	if int(csrcCount) > maxCSRC {
		return nil, ErrTruncated
	}
	if len(buf) < offset+int(csrcCount)*4 {
		return nil, ErrTruncated
	}
	p.CSRC = make([]uint32, csrcCount)
	for i := range p.CSRC {
		j := offset + i*4
		p.CSRC[i] = uint32(buf[j])<<24 | uint32(buf[j+1])<<16 |
			uint32(buf[j+2])<<8 | uint32(buf[j+3])
	}
	offset += int(csrcCount) * 4

	if p.Extension {
		if len(buf) < offset+4 {
			return nil, ErrBadExtension
		}
		p.ExtensionProfile = uint16(buf[offset])<<8 | uint16(buf[offset+1])
		extWords := int(uint16(buf[offset+2])<<8 | uint16(buf[offset+3]))
		offset += 4
		extLen := extWords * 4
		if len(buf) < offset+extLen {
			return nil, ErrBadExtension
		}
		p.ExtensionHeader = buf[offset : offset+extLen]
		offset += extLen
	}

	end := len(buf)
	if p.Padding {
		paddingLen := int(buf[len(buf)-1])
		if paddingLen == 0 || paddingLen > len(buf)-offset {
			return nil, ErrBadPadding
		}
		p.PaddingLen = uint8(paddingLen)
		end -= paddingLen
	}
	if end < offset {
		return nil, ErrBadPadding
	}
	p.Payload = buf[offset:end]
	return p, nil
}
