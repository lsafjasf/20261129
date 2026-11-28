package av1

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// SplitOBUs parses the low-overhead AV1 bitstream OBU framing. Each OBU must
// carry a size field except, as allowed by the format, the final one.
func SplitOBUs(data []byte) ([]OBU, error) {
	var result []OBU
	for offset := 0; offset < len(data); {
		start := offset
		header := data[offset]
		offset++
		if header&0x80 != 0 {
			return nil, fmt.Errorf("OBU at byte %d: forbidden bit is set", start)
		}
		obu := OBU{Type: OBUType((header >> 3) & 0x0f), Offset: start}
		extension := header&0x04 != 0
		hasSize := header&0x02 != 0
		if header&0x01 != 0 {
			return nil, fmt.Errorf("OBU at byte %d: reserved bit is set", start)
		}
		if extension {
			if offset >= len(data) {
				return nil, fmt.Errorf("OBU at byte %d: missing extension header", start)
			}
			ext := data[offset]
			offset++
			obu.TemporalID = (ext >> 5) & 0x07
			obu.SpatialID = (ext >> 3) & 0x03
			if ext&0x07 != 0 {
				return nil, fmt.Errorf("OBU at byte %d: reserved extension bits are set", start)
			}
		}

		payloadLen := len(data) - offset
		if hasSize {
			n, used, err := readLEB128(data[offset:])
			if err != nil {
				return nil, fmt.Errorf("OBU at byte %d: %w", start, err)
			}
			offset += used
			if n > uint64(len(data)-offset) {
				return nil, fmt.Errorf("OBU at byte %d: payload size %d exceeds remaining %d bytes",
					start, n, len(data)-offset)
			}
			payloadLen = int(n)
		}
		obu.Payload = data[offset : offset+payloadLen]
		offset += payloadLen
		result = append(result, obu)
	}
	return result, nil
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
	if len(data) >= 8 {
		return 0, 0, errors.New("invalid LEB128 size")
	}
	return 0, 0, io.ErrUnexpectedEOF
}

// IVFPayload concatenates the frame payloads of an IVF file. The returned
// stream is suitable for Analyze.
func IVFPayload(r io.Reader) ([]byte, error) {
	header := make([]byte, 32)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, fmt.Errorf("IVF header: %w", err)
	}
	if string(header[:4]) != "DKIF" {
		return nil, errors.New("not an IVF file")
	}
	headerLen := int(binary.LittleEndian.Uint16(header[6:8]))
	if headerLen < 32 {
		return nil, fmt.Errorf("invalid IVF header length %d", headerLen)
	}
	if headerLen > 32 {
		if _, err := io.CopyN(io.Discard, r, int64(headerLen-32)); err != nil {
			return nil, fmt.Errorf("IVF extended header: %w", err)
		}
	}

	var payload []byte
	frameHeader := make([]byte, 12)
	for {
		_, err := io.ReadFull(r, frameHeader)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("IVF frame header: %w", err)
		}
		size := binary.LittleEndian.Uint32(frameHeader[:4])
		if uint64(size) > uint64(int(^uint(0)>>1)) {
			return nil, fmt.Errorf("IVF frame is too large: %d", size)
		}
		start := len(payload)
		payload = append(payload, make([]byte, int(size))...)
		if _, err := io.ReadFull(r, payload[start:]); err != nil {
			return nil, fmt.Errorf("IVF frame payload: %w", err)
		}
	}
	return payload, nil
}

// SplitTemporalUnits groups OBUs by temporal delimiters. For streams without
// delimiters it starts a new unit when spatial layer 0 starts another frame.
func SplitTemporalUnits(obus []OBU) []TemporalUnit {
	var units []TemporalUnit
	var current []OBU
	flush := func() {
		if len(current) == 0 {
			return
		}
		units = append(units, TemporalUnit{Index: len(units), OBUs: current})
		current = nil
	}
	for _, obu := range obus {
		if obu.Type == OBUTemporalDelimiter {
			flush()
			current = append(current, obu)
			continue
		}
		startsUnit := obu.SpatialID == 0 &&
			(startsFrame(obu.Type) || obu.Type == OBUSequenceHeader)
		if startsUnit && containsFrame(current) {
			flush()
		}
		current = append(current, obu)
	}
	flush()
	return units
}

func startsFrame(t OBUType) bool {
	return t == OBUFrame || t == OBUFrameHeader
}

func containsFrame(obus []OBU) bool {
	for _, obu := range obus {
		if (obu.Type == OBUFrame || obu.Type == OBUFrameHeader) && obu.SpatialID == 0 {
			return true
		}
	}
	return false
}
