package dnxprobe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

type mxfDescriptor struct {
	kind            byte
	width           *int
	height          *int
	componentDepth  *int
	hSubsampling    *int
	vSubsampling    *int
	pictureCodingUL []byte
	cid             *uint32
	seen            bool
}

func parseMXF(r io.ReaderAt, size int64) (containerProbe, error) {
	var probe containerProbe
	start, err := findMXFStart(r, size)
	if err != nil {
		return probe, err
	}

	var desc mxfDescriptor
	pos := start
	packets := 0
	for pos+17 <= size && packets < 100000 {
		key, valueLen, payloadOff, next, err := readKLV(r, pos, size)
		if err != nil {
			resynced, ok := findNextMXFKey(r, pos+1, size)
			if !ok {
				break
			}
			pos = resynced
			continue
		}
		packets++
		if isMXFMetadataSet(key) {
			if valueLen <= 8<<20 {
				payload, err := readAtFull(r, payloadOff, valueLen)
				if err == nil && (key[14] == 0x28 || key[14] == 0x29) {
					if desc.seen && desc.kind != key[14] {
						return probe, &UnsupportedError{Feature: "MXF file with multiple video descriptors of different types"}
					}
					if err := mergeMXFDescriptor(payload, key[14], &desc); err != nil {
						return probe, err
					}
				}
			}
		} else if isMXFEssenceElement(key) && valueLen >= minHeaderSize {
			readSize := valueLen
			if readSize > maxHeaderRead {
				readSize = maxHeaderRead
			}
			if uint64(payloadOff) < uint64(size) {
				payload, err := readAtFull(r, payloadOff, readSize)
				if err == nil {
					if header, parseErr := parseFrameHeader(payload, valueLen); parseErr == nil {
						sampleSize := valueLen
						if header.MaxCompressedFrame > 0 && sampleSize > header.MaxCompressedFrame {
							// A clip-wrapped essence element can contain the
							// whole clip. Budget one maximum-sized coding unit.
							sampleSize = header.MaxCompressedFrame
						}
						probe.sampleOffset = payloadOff
						probe.sampleSize = sampleSize
						break
					}
				}
			}
		}
		pos = next
	}

	// A damaged index or a clip-wrapped body can make top-level KLV walking
	// stop early. Fall back to a bounded signature scan, never an inference.
	if probe.sampleSize == 0 {
		found, err := scanDNxSample(r, size, start, 64<<20)
		if err != nil {
			return probe, err
		}
		sampleSize, err := inferRawSampleSize(r, size, found.offset)
		if err != nil {
			return probe, err
		}
		probe.sampleOffset, probe.sampleSize = found.offset, sampleSize
	}

	chroma, err := mxfChroma(desc.hSubsampling, desc.vSubsampling)
	if err != nil {
		return probe, err
	}
	probe.info = ContainerInfo{
		Kind:           "mxf",
		Width:          desc.width,
		Height:         desc.height,
		BitDepth:       desc.componentDepth,
		ChromaSampling: chroma,
		CID:            desc.cid,
		SampleOffset:   probe.sampleOffset,
		SampleSize:     probe.sampleSize,
	}
	if desc.kind == 0x29 {
		probe.info.Alpha = ptr(true)
	}
	return probe, nil
}

func findNextMXFKey(r io.ReaderAt, from, limit int64) (int64, bool) {
	const chunkSize = 64 << 10
	if from < 0 {
		from = 0
	}
	scanEnd := from + (64 << 20)
	if scanEnd > limit {
		scanEnd = limit
	}
	signature := []byte{0x06, 0x0e, 0x2b, 0x34}
	for from < scanEnd {
		n := int64(chunkSize)
		if from+n > scanEnd {
			n = scanEnd - from
		}
		buf := make([]byte, n)
		got, err := r.ReadAt(buf, from)
		if got > 0 {
			idx := bytes.Index(buf[:got], signature)
			if idx >= 0 {
				return from + int64(idx), true
			}
		}
		if err != nil {
			return 0, false
		}
		if got < 4 {
			return 0, false
		}
		from += int64(got - 3)
	}
	return 0, false
}

func mergeMXFDescriptor(payload []byte, kind byte, desc *mxfDescriptor) error {
	for pos := 0; pos+4 <= len(payload); {
		tag := binary.BigEndian.Uint16(payload[pos : pos+2])
		length := int(binary.BigEndian.Uint16(payload[pos+2 : pos+4]))
		pos += 4
		if length > len(payload)-pos {
			return fmt.Errorf("%w: MXF local tag 0x%04x overruns descriptor", ErrTruncated, tag)
		}
		value := payload[pos : pos+length]
		switch tag {
		case 0x3201:
			if len(value) == 16 {
				desc.pictureCodingUL = append([]byte(nil), value...)
				if cid := mxfDNxHRCID(value); cid != 0 {
					if desc.cid != nil && *desc.cid != cid {
						return inconsistency("compression ID", fmt.Sprint(*desc.cid), fmt.Sprint(cid), "multiple MXF picture-coding ULs disagree")
					}
					desc.cid = ptr(cid)
				}
			}
		case 0x3203:
			if len(value) == 4 {
				if err := mergeInt(&desc.width, int(binary.BigEndian.Uint32(value)), "width"); err != nil {
					return err
				}
			}
		case 0x3202:
			if len(value) == 4 {
				if err := mergeInt(&desc.height, int(binary.BigEndian.Uint32(value)), "height"); err != nil {
					return err
				}
			}
		case 0x3301:
			if len(value) == 4 {
				if err := mergeInt(&desc.componentDepth, int(binary.BigEndian.Uint32(value)), "component depth"); err != nil {
					return err
				}
			}
		case 0x3302:
			if len(value) == 4 {
				if err := mergeInt(&desc.hSubsampling, int(binary.BigEndian.Uint32(value)), "horizontal subsampling"); err != nil {
					return err
				}
			}
		case 0x3308:
			if len(value) == 4 {
				if err := mergeInt(&desc.vSubsampling, int(binary.BigEndian.Uint32(value)), "vertical subsampling"); err != nil {
					return err
				}
			}
		}
		pos += length
	}
	if kind == 0x29 {
		if err := mergeInt(&desc.hSubsampling, 1, "horizontal subsampling"); err != nil {
			return err
		}
		if err := mergeInt(&desc.vSubsampling, 1, "vertical subsampling"); err != nil {
			return err
		}
	}
	desc.kind = kind
	desc.seen = true
	return nil
}

func mxfDNxHRCID(ul []byte) uint32 {
	if len(ul) != 16 {
		return 0
	}
	prefix := []byte{0x06, 0x0e, 0x2b, 0x34, 0x04, 0x01, 0x01, 0x0a, 0x04, 0x01, 0x02, 0x02, 0x71}
	for i := range prefix {
		if ul[i] != prefix[i] {
			return 0
		}
	}
	switch ul[13] {
	case 0x24:
		return 1270
	case 0x25:
		return 1271
	case 0x26:
		return 1272
	case 0x27:
		return 1273
	case 0x28:
		return 1274
	default:
		return 0
	}
}

func mergeInt(dst **int, value int, field string) error {
	if *dst != nil && **dst != value {
		return inconsistency(field, fmt.Sprint(**dst), fmt.Sprint(value), "multiple MXF descriptors disagree")
	}
	*dst = ptr(value)
	return nil
}

func mxfChroma(h, v *int) (string, error) {
	if h == nil || v == nil {
		return "", nil
	}
	switch {
	case *h == 1 && *v == 1:
		return string(Chroma444), nil
	case *h == 2 && *v == 1:
		return string(Chroma422), nil
	case *h == 2 && *v == 2:
		return string(Chroma420), nil
	default:
		return "", &UnsupportedError{Feature: fmt.Sprintf("MXF %dx%d chroma subsampling", *h, *v)}
	}
}

func findMXFStart(r io.ReaderAt, size int64) (int64, error) {
	n := int64(64 << 10)
	if size < n {
		n = size
	}
	buf := make([]byte, n)
	got, err := r.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	buf = buf[:got]
	signature := []byte{0x06, 0x0e, 0x2b, 0x34, 0x02, 0x05, 0x01, 0x01}
	for i := 0; i+len(signature)+1 <= len(buf); i++ {
		if bytes.Equal(buf[i:i+len(signature)], signature) && buf[i+8] == 0x0d {
			return int64(i), nil
		}
	}
	return 0, &UnsupportedError{Feature: "MXF partition pack"}
}

func readKLV(r io.ReaderAt, off, limit int64) (key []byte, valueLen uint64, payloadOff, next int64, err error) {
	if limit-off < 17 {
		return nil, 0, 0, 0, io.ErrUnexpectedEOF
	}
	key, err = readAtFull(r, off, 16)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if key[0] != 0x06 || key[1] != 0x0e || key[2] != 0x2b || key[3] != 0x34 {
		return nil, 0, 0, 0, fmt.Errorf("invalid MXF KLV key at %d", off)
	}
	lengthByte, err := readAtFull(r, off+16, 1)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	n := 1
	valueLen = uint64(lengthByte[0])
	if lengthByte[0]&0x80 != 0 {
		n = int(lengthByte[0] & 0x7f)
		if n == 0 || n > 8 {
			return nil, 0, 0, 0, fmt.Errorf("invalid MXF BER length at %d", off+16)
		}
		encoded, err := readAtFull(r, off+17, uint64(n))
		if err != nil {
			return nil, 0, 0, 0, err
		}
		valueLen = 0
		for _, b := range encoded {
			if valueLen > (^uint64(0) >> 8) {
				return nil, 0, 0, 0, fmt.Errorf("MXF BER length overflow")
			}
			valueLen = valueLen<<8 | uint64(b)
		}
		n++
	}
	payloadOff = off + 16 + int64(n)
	if valueLen > uint64(limit-payloadOff) {
		return nil, 0, 0, 0, fmt.Errorf("%w: MXF KLV value overruns file", ErrTruncated)
	}
	next = payloadOff + int64(valueLen)
	return key, valueLen, payloadOff, next, nil
}

func isMXFMetadataSet(key []byte) bool {
	return len(key) == 16 &&
		key[4] == 0x02 && key[5] == 0x53 && key[6] == 0x01 && key[7] == 0x01 &&
		key[8] == 0x0d && key[9] == 0x01 && key[10] == 0x01 && key[11] == 0x01 &&
		key[12] == 0x01 && key[13] == 0x01
}

func isMXFEssenceElement(key []byte) bool {
	return len(key) == 16 &&
		key[4] == 0x01 && key[5] == 0x02 && key[6] == 0x01 && key[7] == 0x01 &&
		key[8] == 0x0d && key[9] == 0x01 && key[10] == 0x03 && key[11] == 0x01
}

type sampleRange struct {
	offset int64
	size   uint64
}

func scanDNxSample(r io.ReaderAt, fileSize, start, limit int64) (sampleRange, error) {
	if start < 0 {
		start = 0
	}
	end := start + limit
	if end > fileSize {
		end = fileSize
	}
	buf := make([]byte, end-start)
	n, err := r.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return sampleRange{}, err
	}
	buf = buf[:n]
	for i := 0; i+minHeaderSize <= len(buf); i++ {
		if buf[i] != 0 || buf[i+1] != 0 || buf[i+2] != 2 {
			continue
		}
		if _, _, err := parsePrefix(buf[i : i+5]); err != nil {
			continue
		}
		off := start + int64(i)
		return sampleRange{offset: off, size: uint64(fileSize - off)}, nil
	}
	return sampleRange{}, ErrNotDNx
}
