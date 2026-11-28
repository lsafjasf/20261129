package av1

import (
	"encoding/binary"
	"fmt"
)

type OBUType uint8

const (
	OBUSequenceHeader       OBUType = 1
	OBUTemporalDelimiter    OBUType = 2
	OBUFrameHeader          OBUType = 3
	OBUTileGroup            OBUType = 4
	OBUMetadata             OBUType = 5
	OBUFrame                OBUType = 6
	OBURedundantFrameHeader OBUType = 7
	OBUTileList             OBUType = 8
	OBUPadding              OBUType = 15
)

func (t OBUType) String() string {
	switch t {
	case OBUSequenceHeader:
		return "sequence_header"
	case OBUTemporalDelimiter:
		return "temporal_delimiter"
	case OBUFrameHeader:
		return "frame_header"
	case OBUTileGroup:
		return "tile_group"
	case OBUMetadata:
		return "metadata"
	case OBUFrame:
		return "frame"
	case OBURedundantFrameHeader:
		return "redundant_frame_header"
	case OBUTileList:
		return "tile_list"
	case OBUPadding:
		return "padding"
	default:
		return fmt.Sprintf("reserved_%d", uint8(t))
	}
}

type OBU struct {
	Type         OBUType `json:"type"`
	TemporalID   uint8   `json:"temporal_id"`
	SpatialID    uint8   `json:"spatial_id"`
	Offset       int     `json:"offset"`
	Size         int     `json:"size"`
	HeaderSize   int     `json:"header_size"`
	RawHeaderLen int     `json:"-"`
	Header       []byte  `json:"-"`
	Payload      []byte  `json:"-"`
}

func ParseOBUs(data []byte) ([]OBU, error) {
	var obus []OBU
	for off := 0; off < len(data); {
		obu, next, err := parseOBUAt(data, off)
		if err != nil {
			return obus, fmt.Errorf("OBU at byte %d: %w", off, err)
		}
		obus = append(obus, obu)
		off = next
	}
	return obus, nil
}

func parseOBUAt(data []byte, off int) (OBU, int, error) {
	if off >= len(data) {
		return OBU{}, off, fmt.Errorf("missing OBU header")
	}
	headerSize := 1
	header := data[off]
	if header&0x80 != 0 {
		return OBU{}, off, fmt.Errorf("obu_forbidden_bit is set")
	}
	typ := OBUType((header >> 3) & 0x0f)
	ext := header&0x04 != 0
	hasSize := header&0x02 != 0
	var temporalID, spatialID uint8
	if ext {
		if off+headerSize >= len(data) {
			return OBU{}, off, fmt.Errorf("truncated OBU extension header")
		}
		extHeader := data[off+headerSize]
		headerSize++
		temporalID = (extHeader >> 5) & 0x07
		spatialID = (extHeader >> 3) & 0x03
	}

	payloadSize := 0
	if hasSize {
		size, n, err := readLEB128(data[off+headerSize:])
		if err != nil {
			return OBU{}, off, err
		}
		headerSize += n
		payloadSize = int(size)
	} else {
		payloadSize = len(data) - off - headerSize
	}
	if payloadSize < 0 || off+headerSize+payloadSize > len(data) {
		return OBU{}, off, fmt.Errorf("payload size %d exceeds input", payloadSize)
	}
	next := off + headerSize + payloadSize
	return OBU{
		Type:         typ,
		TemporalID:   temporalID,
		SpatialID:    spatialID,
		Offset:       off,
		Size:         next - off,
		HeaderSize:   headerSize,
		RawHeaderLen: 1 + boolToInt(ext),
		Header:       data[off : off+headerSize],
		Payload:      data[off+headerSize : next],
	}, next, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func readLEB128(data []byte) (uint64, int, error) {
	var value uint64
	for i := 0; i < len(data) && i < 8; i++ {
		b := data[i]
		value |= uint64(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			return value, i + 1, nil
		}
	}
	return 0, 0, fmt.Errorf("invalid or truncated leb128")
}

type IVF struct {
	Width  uint16
	Height uint16
	Frames []IVFFrame
}

type IVFFrame struct {
	Index int    `json:"index"`
	PTS   uint64 `json:"pts"`
	Data  []byte `json:"-"`
}

func ParseIVF(data []byte) (*IVF, error) {
	if len(data) < 32 || string(data[:4]) != "DKIF" {
		return nil, fmt.Errorf("not an IVF file")
	}
	if fourcc := string(data[8:12]); fourcc != "AV01" && fourcc != "AV1 " {
		return nil, fmt.Errorf("unsupported IVF fourcc %q", fourcc)
	}
	headerSize := int(binary.LittleEndian.Uint16(data[6:8]))
	if headerSize < 32 || headerSize > len(data) {
		return nil, fmt.Errorf("invalid IVF header size %d", headerSize)
	}
	ivf := &IVF{
		Width:  binary.LittleEndian.Uint16(data[12:14]),
		Height: binary.LittleEndian.Uint16(data[14:16]),
	}
	for off, index := headerSize, 0; off < len(data); index++ {
		if off+12 > len(data) {
			return nil, fmt.Errorf("truncated IVF frame header at byte %d", off)
		}
		size := int(binary.LittleEndian.Uint32(data[off : off+4]))
		pts := binary.LittleEndian.Uint64(data[off+4 : off+12])
		off += 12
		if size < 0 || off+size > len(data) {
			return nil, fmt.Errorf("IVF frame %d size %d exceeds input", index, size)
		}
		frameData := make([]byte, size)
		copy(frameData, data[off:off+size])
		ivf.Frames = append(ivf.Frames, IVFFrame{Index: index, PTS: pts, Data: frameData})
		off += size
	}
	return ivf, nil
}

func BuildIVF(width, height uint16, frames []IVFFrame) []byte {
	out := make([]byte, 32)
	copy(out, "DKIF")
	binary.LittleEndian.PutUint16(out[4:6], 0)
	binary.LittleEndian.PutUint16(out[6:8], 32)
	copy(out[8:12], "AV01")
	binary.LittleEndian.PutUint16(out[12:14], width)
	binary.LittleEndian.PutUint16(out[14:16], height)
	binary.LittleEndian.PutUint32(out[16:20], 30)
	binary.LittleEndian.PutUint32(out[20:24], 1)
	return BuildIVFFromHeader(out, frames)
}

func BuildIVFFromHeader(header []byte, frames []IVFFrame) []byte {
	out := append([]byte(nil), header...)
	if len(out) < 32 {
		out = append(out, make([]byte, 32-len(out))...)
	}
	binary.LittleEndian.PutUint32(out[24:28], uint32(len(frames)))
	for _, frame := range frames {
		var hdr [12]byte
		binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(frame.Data)))
		binary.LittleEndian.PutUint64(hdr[4:12], frame.PTS)
		out = append(out, hdr[:]...)
		out = append(out, frame.Data...)
	}
	return out
}
