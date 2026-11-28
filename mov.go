package dnxprobe

import (
	"encoding/binary"
	"fmt"
	"io"
)

type movAtom struct {
	offset int64
	size   uint64
	header uint64
	typ    string
}

func (a movAtom) end() int64  { return a.offset + int64(a.size) }
func (a movAtom) data() int64 { return a.offset + int64(a.header) }

type movSampleEntry struct {
	codecTag  string
	width     int
	height    int
	pixelSize int
	cid       *uint32
}

type movTrackSample struct {
	entry  *movSampleEntry
	offset int64
	size   uint64
}

func parseMOV(r io.ReaderAt, size int64) (containerProbe, error) {
	var probe containerProbe
	moov, ok, err := findTopLevelAtom(r, size, "moov")
	if err != nil {
		return probe, err
	}
	if !ok {
		return probe, fmt.Errorf("QuickTime/ISO-BMFF file has no moov atom")
	}

	traks, err := childAtoms(r, moov.data(), moov.end())
	if err != nil {
		return probe, err
	}
	for _, trak := range traks {
		if trak.typ != "trak" {
			continue
		}
		sample, err := parseMOVTrack(r, trak, size)
		if err != nil {
			return probe, err
		}
		if sample == nil {
			continue
		}
		probe.sampleOffset = sample.offset
		probe.sampleSize = sample.size
		probe.info = ContainerInfo{
			Kind:             "quicktime",
			CodecTag:         sample.entry.codecTag,
			Width:            ptr(sample.entry.width),
			Height:           ptr(sample.entry.height),
			CID:              sample.entry.cid,
			NominalPixelSize: sample.entry.pixelSize,
			SampleOffset:     probe.sampleOffset,
			SampleSize:       probe.sampleSize,
		}
		switch sample.entry.pixelSize {
		case 24:
			probe.info.Alpha = ptr(false)
		case 32:
			probe.info.Alpha = ptr(true)
		default:
			probe.warnings = append(probe.warnings,
				fmt.Sprintf("QuickTime nominal pixel size %d is not treated as authoritative alpha metadata", sample.entry.pixelSize))
		}
		return probe, nil
	}
	return probe, ErrNoVideoTrack
}

func parseMOVTrack(r io.ReaderAt, trak movAtom, fileSize int64) (*movTrackSample, error) {
	children, err := childAtoms(r, trak.data(), trak.end())
	if err != nil {
		return nil, err
	}
	isVideo := false
	var stbl *movAtom
	for _, child := range children {
		switch child.typ {
		case "mdia":
			mdiaChildren, err := childAtoms(r, child.data(), child.end())
			if err != nil {
				return nil, err
			}
			for _, mdiaChild := range mdiaChildren {
				switch mdiaChild.typ {
				case "hdlr":
					handler, err := readHandlerType(r, mdiaChild)
					if err != nil {
						return nil, err
					}
					isVideo = handler == "vide"
				case "minf":
					minfChildren, err := childAtoms(r, mdiaChild.data(), mdiaChild.end())
					if err != nil {
						return nil, err
					}
					for _, minfChild := range minfChildren {
						if minfChild.typ == "stbl" {
							value := minfChild
							stbl = &value
						}
					}
				}
			}
		}
	}
	if !isVideo || stbl == nil {
		return nil, nil
	}
	stblChildren, err := childAtoms(r, stbl.data(), stbl.end())
	if err != nil {
		return nil, err
	}
	var entry *movSampleEntry
	var stcoOffsets []uint64
	var firstSampleSize uint64
	for _, child := range stblChildren {
		switch child.typ {
		case "stsd":
			entry, err = parseMOVSampleDescriptions(r, child)
			if err != nil {
				return nil, err
			}
		case "stco":
			stcoOffsets, err = parseChunkOffsets32(r, child)
			if err != nil {
				return nil, err
			}
		case "co64":
			stcoOffsets, err = parseChunkOffsets64(r, child)
			if err != nil {
				return nil, err
			}
		case "stsz":
			firstSampleSize, err = parseFirstSampleSize(r, child)
			if err != nil {
				return nil, err
			}
		}
	}
	if entry == nil {
		return nil, nil
	}
	if len(stcoOffsets) == 0 {
		return nil, fmt.Errorf("DNx QuickTime track has no chunk offsets")
	}
	if firstSampleSize == 0 {
		return nil, fmt.Errorf("DNx QuickTime track has no sample size")
	}
	entryOffset := int64(stcoOffsets[0])
	if err := checkRange(entryOffset, firstSampleSize, fileSize); err != nil {
		return nil, err
	}
	return &movTrackSample{entry: entry, offset: entryOffset, size: firstSampleSize}, nil
}

func readHandlerType(r io.ReaderAt, hdlr movAtom) (string, error) {
	if hdlr.size < hdlr.header+12 {
		return "", fmt.Errorf("%w: short hdlr atom", ErrTruncated)
	}
	buf, err := readAtFull(r, hdlr.data(), 12)
	if err != nil {
		return "", err
	}
	return string(buf[8:12]), nil
}

func parseMOVSampleDescriptions(r io.ReaderAt, stsd movAtom) (*movSampleEntry, error) {
	if stsd.size < stsd.header+8 {
		return nil, fmt.Errorf("%w: short stsd atom", ErrTruncated)
	}
	header, err := readAtFull(r, stsd.data(), 8)
	if err != nil {
		return nil, err
	}
	count := binary.BigEndian.Uint32(header[4:8])
	pos := stsd.data() + 8
	for i := uint32(0); i < count && pos+8 <= stsd.end(); i++ {
		entry, next, err := readMOVAtom(r, pos, stsd.end())
		if err != nil {
			return nil, err
		}
		switch entry.typ {
		case "AVdn", "AVdh", "AVd1":
			parsed, err := parseMOVVideoEntry(r, entry)
			if err != nil {
				return nil, err
			}
			return parsed, nil
		}
		pos = next
	}
	return nil, nil
}

func parseMOVVideoEntry(r io.ReaderAt, entry movAtom) (*movSampleEntry, error) {
	// A classic VisualSampleEntry is 86 bytes including size/type. Width,
	// height, and depth are at fixed payload offsets.
	if entry.size < 86 {
		return nil, fmt.Errorf("%w: short %s sample entry", ErrTruncated, entry.typ)
	}
	buf, err := readAtFull(r, entry.data(), 78)
	if err != nil {
		return nil, err
	}
	out := &movSampleEntry{
		codecTag:  entry.typ,
		width:     int(binary.BigEndian.Uint16(buf[24:26])),
		height:    int(binary.BigEndian.Uint16(buf[26:28])),
		pixelSize: int(binary.BigEndian.Uint16(buf[74:76])),
	}
	if out.width < 1 || out.height < 1 {
		return nil, fmt.Errorf("invalid %s sample dimensions %dx%d", entry.typ, out.width, out.height)
	}

	children, err := childAtoms(r, entry.data()+78, entry.end())
	if err != nil {
		return nil, err
	}
	var adhrCID, aresCID *uint32
	for _, child := range children {
		switch child.typ {
		case "ADHR":
			payload, err := readAtomPayloadMin(r, child, 12)
			if err != nil {
				return nil, err
			}
			cid, err := parseAvidCID(payload, "ADHR")
			if err != nil {
				return nil, err
			}
			adhrCID = &cid
		case "ARES":
			payload, err := readAtomPayloadMin(r, child, 12)
			if err != nil {
				return nil, err
			}
			cid, err := parseAvidCID(payload, "ARES")
			if err != nil {
				return nil, err
			}
			aresCID = &cid
		}
	}
	if adhrCID != nil && aresCID != nil && *adhrCID != *aresCID {
		return nil, fmt.Errorf("container CID disagreement: ADHR=%d ARES=%d", *adhrCID, *aresCID)
	}
	if adhrCID != nil {
		out.cid = adhrCID
	} else {
		out.cid = aresCID
	}
	return out, nil
}

func parseAvidCID(payload []byte, atomType string) (uint32, error) {
	if len(payload) >= 12 && string(payload[:4]) == atomType && string(payload[4:8]) == "0001" {
		return binary.BigEndian.Uint32(payload[8:12]), nil
	}
	if len(payload) >= 8 && string(payload[:4]) == "0001" {
		return binary.BigEndian.Uint32(payload[4:8]), nil
	}
	return 0, fmt.Errorf("unsupported %s payload version", atomType)
}

func parseChunkOffsets32(r io.ReaderAt, atom movAtom) ([]uint64, error) {
	buf, err := readAtomPayloadMin(r, atom, 8)
	if err != nil {
		return nil, err
	}
	count := binary.BigEndian.Uint32(buf[4:8])
	if count > 1<<24 {
		return nil, fmt.Errorf("unreasonable chunk count %d", count)
	}
	payload, err := readAtFull(r, atom.data()+8, uint64(count)*4)
	if err != nil {
		return nil, err
	}
	out := make([]uint64, count)
	for i := range out {
		out[i] = uint64(binary.BigEndian.Uint32(payload[i*4 : i*4+4]))
	}
	return out, nil
}

func parseChunkOffsets64(r io.ReaderAt, atom movAtom) ([]uint64, error) {
	buf, err := readAtomPayloadMin(r, atom, 8)
	if err != nil {
		return nil, err
	}
	count := binary.BigEndian.Uint32(buf[4:8])
	if count > 1<<24 {
		return nil, fmt.Errorf("unreasonable chunk count %d", count)
	}
	payload, err := readAtFull(r, atom.data()+8, uint64(count)*8)
	if err != nil {
		return nil, err
	}
	out := make([]uint64, count)
	for i := range out {
		out[i] = binary.BigEndian.Uint64(payload[i*8 : i*8+8])
	}
	return out, nil
}

func parseFirstSampleSize(r io.ReaderAt, atom movAtom) (uint64, error) {
	buf, err := readAtomPayloadMin(r, atom, 12)
	if err != nil {
		return 0, err
	}
	defaultSize := binary.BigEndian.Uint32(buf[4:8])
	count := binary.BigEndian.Uint32(buf[8:12])
	if count == 0 {
		return 0, nil
	}
	if defaultSize != 0 {
		return uint64(defaultSize), nil
	}
	entry, err := readAtFull(r, atom.data()+12, 4)
	if err != nil {
		return 0, err
	}
	return uint64(binary.BigEndian.Uint32(entry)), nil
}

func readAtomPayloadMin(r io.ReaderAt, atom movAtom, n uint64) ([]byte, error) {
	if atom.size < atom.header+n {
		return nil, fmt.Errorf("%w: short %s atom", ErrTruncated, atom.typ)
	}
	return readAtFull(r, atom.data(), n)
}

func findTopLevelAtom(r io.ReaderAt, size int64, typ string) (movAtom, bool, error) {
	var zero movAtom
	pos := int64(0)
	for pos+8 <= size {
		atom, next, err := readMOVAtom(r, pos, size)
		if err != nil {
			return zero, false, err
		}
		if atom.typ == typ {
			return atom, true, nil
		}
		pos = next
	}
	return zero, false, nil
}

func childAtoms(r io.ReaderAt, start, end int64) ([]movAtom, error) {
	var out []movAtom
	for start+8 <= end {
		atom, next, err := readMOVAtom(r, start, end)
		if err != nil {
			return nil, err
		}
		out = append(out, atom)
		start = next
	}
	return out, nil
}

func readMOVAtom(r io.ReaderAt, off, limit int64) (movAtom, int64, error) {
	var atom movAtom
	if limit-off < 8 {
		return atom, off, io.ErrUnexpectedEOF
	}
	header, err := readAtFull(r, off, 8)
	if err != nil {
		return atom, off, err
	}
	size32 := binary.BigEndian.Uint32(header[0:4])
	typ := string(header[4:8])
	atom = movAtom{offset: off, size: uint64(size32), header: 8, typ: typ}
	if size32 == 1 {
		large, err := readAtFull(r, off+8, 8)
		if err != nil {
			return atom, off, err
		}
		atom.size = binary.BigEndian.Uint64(large)
		atom.header = 16
	} else if size32 == 0 {
		atom.size = uint64(limit - off)
	}
	if atom.size < atom.header {
		return atom, off, fmt.Errorf("invalid %s atom size %d", typ, atom.size)
	}
	if atom.size > uint64(limit-off) {
		return atom, off, fmt.Errorf("%w: %s atom extends past parent", ErrTruncated, typ)
	}
	return atom, atom.end(), nil
}

func checkRange(off int64, size uint64, limit int64) error {
	if off < 0 || size == 0 {
		return fmt.Errorf("invalid sample range offset=%d size=%d", off, size)
	}
	if off > limit || uint64(limit-off) < size {
		return fmt.Errorf("%w: sample [%d,%d) exceeds file", ErrTruncated, off, off+int64(size))
	}
	return nil
}
