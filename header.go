package dnxprobe

import (
	"encoding/binary"
	"fmt"
)

const (
	baseHeaderSize = 0x280
	minHeaderSize  = 0x2d
	maxDimension   = 16384
)

// Header is the fully validated content of a VC-3 coding-unit header.
type Header struct {
	Profile            string           `json:"profile"`
	CID                uint32           `json:"compression_id"`
	Width              int              `json:"width"`
	Height             int              `json:"height"`
	StoredHeight       int              `json:"stored_height"`
	BitDepth           int              `json:"bit_depth"`
	ChromaSampling     ChromaSampling   `json:"chroma_sampling"`
	ColorModel         ColorModel       `json:"color_model"`
	Alpha              bool             `json:"alpha"`
	AlphaCompression   AlphaCompression `json:"alpha_compression"`
	PreMultipliedAlpha bool             `json:"premultiplied_alpha"`
	Interlaced         bool             `json:"interlaced"`
	FieldEncoded       bool             `json:"field_encoded"`
	HeaderSize         int              `json:"header_size"`
	DataOffset         int              `json:"data_offset"`
	MacroblockHeight   int              `json:"macroblock_height"`
	MaxCompressedFrame uint64           `json:"max_compressed_frame_bytes"`
}

// ParseFrameHeader validates one DNxHD/DNxHR coding-unit header. Only the
// first header (at data[0]) is considered. It never infers format fields from
// the profile name: bit depth, chroma sampling, and alpha all come from their
// dedicated header fields and are checked against the compression ID contract.
func ParseFrameHeader(data []byte) (Header, error) {
	return parseFrameHeader(data, uint64(len(data)))
}

func parseFrameHeader(data []byte, declaredSize uint64) (Header, error) {
	var h Header
	if len(data) < minHeaderSize {
		return h, fmt.Errorf("%w: header needs at least %d bytes, got %d", ErrTruncated, minHeaderSize, len(data))
	}

	headerSize, _, err := parsePrefix(data)
	if err != nil {
		return h, err
	}
	if declaredSize < uint64(headerSize) {
		return h, fmt.Errorf("%w: coding unit is %d bytes, header is %d", ErrTruncated, declaredSize, headerSize)
	}
	if len(data) < headerSize {
		return h, fmt.Errorf("%w: need %d header bytes, got %d", ErrTruncated, headerSize, len(data))
	}

	if data[0x05]&0xe8 != 0 || data[0x05]&0x03 == 0 {
		return h, fmt.Errorf("invalid coding-control-A byte 0x%02x", data[0x05])
	}
	if data[0x06]&0xcf != 0x80 {
		return h, fmt.Errorf("invalid coding-control-A byte 0x%02x", data[0x06])
	}
	if data[0x07]&0xf8 != 0xa0 {
		return h, fmt.Errorf("invalid coding-control-A alpha byte 0x%02x", data[0x07])
	}

	h.HeaderSize = headerSize
	h.Alpha = data[0x07]&0x01 != 0
	lla := data[0x07]&0x02 != 0
	h.PreMultipliedAlpha = data[0x07]&0x04 != 0

	h.StoredHeight = int(binary.BigEndian.Uint16(data[0x18:0x1a]))
	h.Width = int(binary.BigEndian.Uint16(data[0x1a:0x1c]))
	nal := int(binary.BigEndian.Uint16(data[0x1d:0x1f]))
	if h.Width < 1 || h.Width > maxDimension || h.StoredHeight < 1 || h.StoredHeight > maxDimension {
		return h, fmt.Errorf("invalid image geometry %dx%d", h.Width, h.StoredHeight)
	}
	if nal != h.StoredHeight {
		return h, fmt.Errorf("ALPF %d and NAL %d disagree", h.StoredHeight, nal)
	}

	if data[0x21]&0x1f != 0x18 {
		return h, fmt.Errorf("invalid sample-bit-depth signature byte 0x%02x", data[0x21])
	}
	switch data[0x21] >> 5 {
	case 1:
		h.BitDepth = 8
	case 2:
		h.BitDepth = 10
	case 3:
		h.BitDepth = 12
	default:
		return h, fmt.Errorf("invalid sample bit depth code %d", data[0x21]>>5)
	}
	if data[0x22]&0xf9 != 0x88 {
		return h, fmt.Errorf("invalid image-geometry signature byte 0x%02x", data[0x22])
	}
	h.Interlaced = data[0x22]&0x04 != 0

	h.CID = binary.BigEndian.Uint32(data[0x28:0x2c])
	if !knownCID(h.CID) {
		return h, &UnsupportedError{Feature: fmt.Sprintf("compression ID %d", h.CID)}
	}
	if got := int(data[4]); got != expectedHVN(h.CID) {
		return h, fmt.Errorf("CID %d requires header version %d, got %d", h.CID, expectedHVN(h.CID), got)
	}
	h.Profile = profileForCID(h.CID)
	ffc := data[0x05] & 0x03
	macf := data[0x06]&0x20 != 0
	if (h.CID == 1260) != macf {
		return h, fmt.Errorf("CID %d has an invalid macroblock adaptive-control flag", h.CID)
	}

	controlB := data[0x2c]
	ffe := controlB&0x80 != 0
	ssc := (controlB >> 5) & 0x03
	clv := (controlB >> 1) & 0x03
	clf := controlB&0x01 != 0
	if controlB&0x18 != 0 {
		return h, fmt.Errorf("reserved coding-control-B bits are set: 0x%02x", controlB)
	}

	switch ssc {
	case 0:
		h.ChromaSampling = Chroma422
	case 1:
		h.ChromaSampling = Chroma420
	case 2:
		h.ChromaSampling = Chroma444
	default:
		return h, fmt.Errorf("reserved chroma subsampling code %d", ssc)
	}
	if clf {
		h.ColorModel = ColorRGB
	} else {
		h.ColorModel = ColorYCbCr
	}

	if clf && h.CID != 1256 && h.CID != 1270 {
		return h, fmt.Errorf("RGB coding is not permitted for CID %d", h.CID)
	}
	if h.CID == 1256 && !clf {
		return h, fmt.Errorf("CID 1256 must use RGB coding")
	}
	if h.PreMultipliedAlpha && (!h.Alpha || clv != 3) {
		return h, fmt.Errorf("premultiplied alpha requires an alpha plane and out-of-band color volume")
	}
	if err := profileCheck(h.CID, h.BitDepth, h.ChromaSampling, h.Alpha, lla); err != nil {
		return h, err
	}
	expectedInterlaced := h.CID == 1241 || h.CID == 1242 || h.CID == 1243 || h.CID == 1244 || h.CID == 1260
	if h.Interlaced != expectedInterlaced {
		return h, fmt.Errorf("CID %d has the wrong source scan type", h.CID)
	}
	if lla {
		h.AlphaCompression = AlphaRLE
	} else if h.Alpha {
		h.AlphaCompression = AlphaDCT
	} else {
		h.AlphaCompression = AlphaNone
	}

	if h.Interlaced {
		switch h.CID {
		case 1260:
			if !ffe {
				return h, fmt.Errorf("interlaced CID 1260 must use frame encoding")
			}
			if ffc != 1 {
				return h, fmt.Errorf("interlaced frame encoding requires FFC=1, got %d", ffc)
			}
		default:
			if ffe {
				return h, fmt.Errorf("interlaced CID %d must use field encoding", h.CID)
			}
			if ffc < 2 {
				return h, fmt.Errorf("interlaced field encoding requires FFC=2 or 3, got %d", ffc)
			}
		}
	} else {
		if !ffe {
			return h, fmt.Errorf("progressive pictures must use frame encoding")
		}
		if ffc != 1 {
			return h, fmt.Errorf("progressive pictures require FFC=1, got %d", ffc)
		}
	}

	h.MacroblockHeight = int(binary.BigEndian.Uint16(data[0x16c:0x16e]))
	if h.MacroblockHeight < 1 || h.MacroblockHeight > 512 {
		return h, fmt.Errorf("invalid macroblock height %d", h.MacroblockHeight)
	}
	if h.MacroblockHeight != (h.StoredHeight+15)/16 {
		return h, fmt.Errorf("macroblock height %d disagrees with image height %d", h.MacroblockHeight, h.StoredHeight)
	}
	h.FieldEncoded = h.Interlaced && !ffe
	h.Height = h.StoredHeight
	if h.FieldEncoded && (h.StoredHeight+15)/16 == h.MacroblockHeight {
		h.Height = h.StoredHeight * 2
	}

	scanEnd := 0x170 + h.MacroblockHeight*4
	if h.MacroblockHeight > 68 {
		if !isDNxHRCID(h.CID) {
			return h, fmt.Errorf("macroblock height %d is too large for HD header version", h.MacroblockHeight)
		}
		h.DataOffset = scanEnd
	} else {
		h.DataOffset = baseHeaderSize
	}
	if h.DataOffset != headerSize {
		return h, fmt.Errorf("header size 0x%x disagrees with macroblock table end 0x%x", headerSize, h.DataOffset)
	}
	if declaredSize < uint64(h.DataOffset) {
		return h, fmt.Errorf("%w: coding unit is %d bytes, payload starts at %d", ErrTruncated, declaredSize, h.DataOffset)
	}
	availablePayload := declaredSize - uint64(h.DataOffset)
	previous := uint32(0)
	for i := 0; i < h.MacroblockHeight; i++ {
		off := 0x170 + i*4
		index := binary.BigEndian.Uint32(data[off : off+4])
		if availablePayload > 0 {
			if uint64(index) >= availablePayload {
				return h, fmt.Errorf("macroblock scan index %d points outside the coding unit", i)
			}
			if i > 0 && index < previous {
				return h, fmt.Errorf("macroblock scan indices are not monotonic at row %d", i)
			}
		}
		previous = index
	}

	h.MaxCompressedFrame = maxCompressedFrameSize(h.CID, h.Width, h.Height)
	return h, nil
}

func parsePrefix(data []byte) (headerSize, hvn int, err error) {
	hs := int(binary.BigEndian.Uint32(data[0:4]))
	hvn = int(data[4])
	switch hvn {
	case 1, 2:
		if hs != baseHeaderSize {
			return 0, 0, fmt.Errorf("%w: HD header version %d has size 0x%x", ErrNotDNx, hvn, hs)
		}
	case 3:
		if hs < baseHeaderSize || hs > 0x2170 || hs%4 != 0 {
			return 0, 0, fmt.Errorf("%w: invalid resolution-independent header size 0x%x", ErrNotDNx, hs)
		}
	default:
		return 0, 0, fmt.Errorf("%w: unknown header version %d", ErrNotDNx, hvn)
	}
	return hs, hvn, nil
}

func maxCompressedFrameSize(cid uint32, width, height int) uint64 {
	mbCount := uint64((width+15)/16) * uint64((height+15)/16)
	var numerator, denominator uint64
	switch cid {
	case 1270:
		numerator, denominator = 57344, 255
	case 1271, 1272:
		numerator, denominator = 28672, 255
	case 1273:
		numerator, denominator = 18944, 255
	case 1274:
		numerator, denominator = 5888, 255
	default:
		switch cid {
		case 1235, 1238, 1241, 1243:
			return 917504
		case 1242, 1244:
			return 606208
		case 1237:
			return 606208
		case 1250, 1251:
			return 458752
		case 1252:
			return 303104
		case 1253:
			return 188416
		case 1256:
			return 1835008
		case 1258:
			return 212992
		case 1259:
			return 417792
		case 1260:
			return 835584
		default:
			return 0
		}
	}
	size := mbCount * numerator / denominator
	size = (size + 2048) / 4096 * 4096
	if size < 8192 {
		size = 8192
	}
	return size
}
