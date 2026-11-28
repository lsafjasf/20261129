package dnxprobe

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxHeaderRead = 0x2170

type containerProbe struct {
	info         ContainerInfo
	sampleOffset int64
	sampleSize   uint64
	warnings     []string
}

// ProbeFile inspects path and returns only fully cross-validated information.
// If the wrapper and bitstream disagree, it returns *InconsistencyError.
func ProbeFile(path string, cfg EstimateConfig) (StreamInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return StreamInfo{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return StreamInfo{}, err
	}
	return ProbeReaderAt(f, st.Size(), path, cfg)
}

// ProbeReaderAt is the seekable-reader form of ProbeFile. name is used only to
// disambiguate container detection and is not opened.
func ProbeReaderAt(r io.ReaderAt, size int64, name string, cfg EstimateConfig) (StreamInfo, error) {
	if size < 0 {
		return StreamInfo{}, fmt.Errorf("negative input size")
	}
	if size == 0 {
		return StreamInfo{}, ErrTruncated
	}
	kind, err := detectContainer(r, size, name)
	if err != nil {
		return StreamInfo{}, err
	}

	var probe containerProbe
	switch kind {
	case "quicktime":
		probe, err = parseMOV(r, size)
	case "mxf":
		probe, err = parseMXF(r, size)
	case "raw":
		probe, err = parseRaw(r, size)
	default:
		return StreamInfo{}, &UnsupportedError{Feature: kind + " container"}
	}
	if err != nil {
		return StreamInfo{}, err
	}
	if probe.sampleOffset < 0 || probe.sampleSize == 0 {
		return StreamInfo{}, fmt.Errorf("container did not identify a usable video sample")
	}
	if uint64(probe.sampleOffset) >= uint64(size) {
		return StreamInfo{}, fmt.Errorf("%w: sample offset is past EOF", ErrTruncated)
	}
	if probe.sampleSize > uint64(size)-uint64(probe.sampleOffset) {
		return StreamInfo{}, fmt.Errorf("%w: sample extends past EOF", ErrTruncated)
	}

	readSize := probe.sampleSize
	if readSize > maxHeaderRead {
		readSize = maxHeaderRead
	}
	if remain := uint64(size) - uint64(probe.sampleOffset); readSize > remain {
		readSize = remain
	}
	buf := make([]byte, readSize)
	n, err := r.ReadAt(buf, probe.sampleOffset)
	if err != nil && !errors.Is(err, io.EOF) {
		return StreamInfo{}, err
	}
	if n == 0 {
		return StreamInfo{}, ErrTruncated
	}

	header, err := parseFrameHeader(buf[:n], probe.sampleSize)
	if err != nil {
		return StreamInfo{}, err
	}
	if err := validateAgainstContainer(header, probe); err != nil {
		return StreamInfo{}, err
	}

	compressed := probe.sampleSize
	if compressed < header.MaxCompressedFrame {
		compressed = header.MaxCompressedFrame
	}
	info := StreamInfo{
		Container:            probe.info,
		Profile:              header.Profile,
		CID:                  header.CID,
		Width:                header.Width,
		Height:               header.Height,
		BitDepth:             header.BitDepth,
		ChromaSampling:       header.ChromaSampling,
		ColorModel:           header.ColorModel,
		Alpha:                header.Alpha,
		AlphaCompression:     header.AlphaCompression,
		PreMultipliedAlpha:   header.PreMultipliedAlpha,
		Interlaced:           header.Interlaced,
		FieldEncoded:         header.FieldEncoded,
		MaxCompressedFrame:   compressed,
		InspectedFrameOffset: probe.sampleOffset,
		InspectedFrameSize:   probe.sampleSize,
		Warnings:             append([]string(nil), probe.warnings...),
	}
	estimate, err := EstimateResources(info, cfg)
	if err != nil {
		return StreamInfo{}, err
	}
	info.Resource = estimate
	return info, nil
}

func detectContainer(r io.ReaderAt, size int64, name string) (string, error) {
	n := int64(64)
	if size < n {
		n = size
	}
	buf := make([]byte, n)
	read, err := r.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	buf = buf[:read]
	ext := strings.ToLower(filepath.Ext(name))

	if len(buf) >= 4 && bytes.Equal(buf[:4], []byte{0x06, 0x0e, 0x2b, 0x34}) {
		return "mxf", nil
	}
	if bytes.Contains(buf, []byte{0x06, 0x0e, 0x2b, 0x34, 0x02, 0x05, 0x01, 0x01}) {
		return "mxf", nil
	}
	if isISOBaseMedia(buf) {
		return "quicktime", nil
	}
	switch ext {
	case ".mov", ".qt", ".mp4", ".m4v":
		return "quicktime", nil
	case ".mxf":
		return "mxf", nil
	}
	if len(buf) >= 5 {
		if _, _, err := parsePrefix(buf[:5]); err == nil {
			return "raw", nil
		}
	}
	if hasDNxHeader(buf) {
		return "raw", nil
	}
	return "unknown", &UnsupportedError{Feature: "container (recognized wrappers: QuickTime/ISO-BMFF, MXF, raw VC-3)"}
}

func isISOBaseMedia(buf []byte) bool {
	if len(buf) < 8 {
		return false
	}
	switch string(buf[4:8]) {
	case "ftyp", "moov", "mdat", "wide", "free", "skip":
		return true
	default:
		return false
	}
}

func hasDNxHeader(buf []byte) bool {
	for i := 0; i+minHeaderSize <= len(buf); i++ {
		if buf[i] != 0 || buf[i+1] != 0 || buf[i+2] != 2 {
			continue
		}
		if _, _, err := parsePrefix(buf[i : i+5]); err == nil {
			return true
		}
	}
	return false
}

func parseRaw(r io.ReaderAt, size int64) (containerProbe, error) {
	probe := containerProbe{
		info: ContainerInfo{Kind: "raw"},
	}
	const scanLimit = 64 << 20
	limit := size
	if limit > scanLimit {
		limit = scanLimit
	}
	buf := make([]byte, limit)
	n, err := r.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return probe, err
	}
	buf = buf[:n]
	for i := 0; i+minHeaderSize <= len(buf); i++ {
		if buf[i] != 0 || buf[i+1] != 0 || buf[i+2] != 2 {
			continue
		}
		if _, _, err := parsePrefix(buf[i : i+5]); err != nil {
			continue
		}
		sampleSize, err := inferRawSampleSize(r, size, int64(i))
		if err != nil {
			continue
		}
		probe.sampleOffset = int64(i)
		probe.sampleSize = sampleSize
		return probe, nil
	}
	return probe, ErrNotDNx
}

func inferRawSampleSize(r io.ReaderAt, fileSize, off int64) (uint64, error) {
	readSize := fileSize - off
	if readSize > maxHeaderRead {
		readSize = maxHeaderRead
	}
	buf := make([]byte, readSize)
	n, err := r.ReadAt(buf, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	if n == 0 {
		return 0, ErrTruncated
	}
	h, err := parseFrameHeader(buf[:n], uint64(fileSize-off))
	if err != nil {
		return 0, err
	}
	if h.MaxCompressedFrame > 0 && h.MaxCompressedFrame < uint64(fileSize-off) {
		return h.MaxCompressedFrame, nil
	}
	return uint64(fileSize - off), nil
}

func validateAgainstContainer(h Header, probe containerProbe) error {
	info := probe.info
	if info.CID != nil && *info.CID != h.CID {
		return inconsistency("compression ID", fmt.Sprint(h.CID), fmt.Sprint(*info.CID), "wrapper profile tag differs from the coding-unit header")
	}
	if info.Width != nil && *info.Width != h.Width {
		return inconsistency("width", fmt.Sprint(h.Width), fmt.Sprint(*info.Width), "wrapper display/stored width differs from the coding-unit header")
	}
	if info.Height != nil && *info.Height != h.Height {
		return inconsistency("height", fmt.Sprint(h.Height), fmt.Sprint(*info.Height), "wrapper height differs from the effective frame height")
	}
	if info.BitDepth != nil && *info.BitDepth != h.BitDepth {
		return inconsistency("bit depth", fmt.Sprint(h.BitDepth), fmt.Sprint(*info.BitDepth), "wrapper component depth differs from the bitstream sample depth")
	}
	if info.ChromaSampling != "" && info.ChromaSampling != string(h.ChromaSampling) {
		return inconsistency("chroma sampling", string(h.ChromaSampling), info.ChromaSampling, "wrapper subsampling differs from the coding-unit header")
	}
	if info.Alpha != nil && *info.Alpha != h.Alpha {
		return inconsistency("alpha presence", fmt.Sprint(h.Alpha), fmt.Sprint(*info.Alpha), "wrapper declares a different alpha layout")
	}
	if info.CodecTag != "" {
		switch info.CodecTag {
		case "AVdh":
			if !isDNxHRCID(h.CID) {
				return inconsistency("profile", h.Profile, info.CodecTag, "AVdh sample entry is only valid for DNxHR CIDs 1270-1274")
			}
		case "AVdn", "AVd1":
			if isDNxHRCID(h.CID) {
				return inconsistency("profile", h.Profile, info.CodecTag, "DNxHR CID is stored under a DNxHD sample entry")
			}
		default:
			return &UnsupportedError{Feature: fmt.Sprintf("QuickTime sample entry %q", info.CodecTag)}
		}
	}
	return nil
}

func readAtFull(r io.ReaderAt, off int64, size uint64) ([]byte, error) {
	if size > uint64(^uint(0)>>1) {
		return nil, fmt.Errorf("allocation too large: %d", size)
	}
	buf := make([]byte, int(size))
	n, err := r.ReadAt(buf, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if n != len(buf) {
		return nil, fmt.Errorf("%w: wanted %d bytes at %d, got %d", ErrTruncated, size, off, n)
	}
	return buf, nil
}
