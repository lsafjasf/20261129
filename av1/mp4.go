package av1

import (
	"encoding/binary"
	"fmt"
)

type mp4Box struct {
	typ     string
	start   int
	payload int
	end     int
}

func ParseMP4Samples(data []byte) ([]IVFFrame, error) {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return nil, fmt.Errorf("not an ISO-BMFF/MP4 file")
	}
	top, err := mp4Boxes(data, 0, len(data), 0)
	if err != nil {
		return nil, err
	}
	moov := findMP4Box(top, "moov")
	if moov == nil {
		return nil, fmt.Errorf("MP4 has no moov box")
	}
	traks, err := mp4Boxes(data, moov.payload, moov.end, 1)
	if err != nil {
		return nil, err
	}
	for _, trak := range traks {
		if trak.typ != "trak" {
			continue
		}
		stbl, err := findMP4Path(data, trak, "mdia", "minf", "stbl")
		if err != nil {
			return nil, err
		}
		if stbl == nil {
			continue
		}
		configOBUs, ok, err := mp4AV1SampleEntry(data, stbl)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		frames, err := extractMP4Samples(data, stbl)
		if err != nil {
			return nil, err
		}
		if len(frames) > 0 && !hasOBUType(frames[0].Data, OBUSequenceHeader) && len(configOBUs) > 0 {
			frames[0].Data = append(append([]byte(nil), configOBUs...), frames[0].Data...)
		}
		return frames, nil
	}
	return nil, fmt.Errorf("MP4 has no av01 video track")
}

func mp4Boxes(data []byte, start, end, depth int) ([]mp4Box, error) {
	if depth > 12 {
		return nil, fmt.Errorf("MP4 box nesting too deep")
	}
	var boxes []mp4Box
	for off := start; off < end; {
		if off+8 > end {
			return nil, fmt.Errorf("truncated MP4 box at %d", off)
		}
		size := int(binary.BigEndian.Uint32(data[off : off+4]))
		typ := string(data[off+4 : off+8])
		header := 8
		if size == 1 {
			if off+16 > end {
				return nil, fmt.Errorf("truncated 64-bit MP4 box at %d", off)
			}
			large := binary.BigEndian.Uint64(data[off+8 : off+16])
			if large > uint64(end-off) {
				return nil, fmt.Errorf("MP4 box %q exceeds container", typ)
			}
			size = int(large)
			header = 16
		} else if size == 0 {
			size = end - off
		}
		if size < header || off+size > end {
			return nil, fmt.Errorf("invalid MP4 box %q size %d at %d", typ, size, off)
		}
		boxes = append(boxes, mp4Box{typ: typ, start: off, payload: off + header, end: off + size})
		off += size
	}
	return boxes, nil
}

func findMP4Box(boxes []mp4Box, typ string) *mp4Box {
	for i := range boxes {
		if boxes[i].typ == typ {
			return &boxes[i]
		}
	}
	return nil
}

func findMP4Path(data []byte, parent mp4Box, path ...string) (*mp4Box, error) {
	current := parent
	for _, typ := range path {
		children, err := mp4Boxes(data, current.payload, current.end, 8)
		if err != nil {
			return nil, err
		}
		next := findMP4Box(children, typ)
		if next == nil {
			return nil, nil
		}
		current = *next
	}
	return &current, nil
}

func mp4AV1SampleEntry(data []byte, stbl *mp4Box) ([]byte, bool, error) {
	stsd, err := findMP4Path(data, *stbl, "stsd")
	if err != nil || stsd == nil {
		return nil, false, err
	}
	p := stsd.payload
	if p+8 > stsd.end {
		return nil, false, fmt.Errorf("truncated stsd")
	}
	count := int(binary.BigEndian.Uint32(data[p+4 : p+8]))
	off := p + 8
	for i := 0; i < count; i++ {
		if off+8 > stsd.end {
			return nil, false, fmt.Errorf("truncated stsd entry")
		}
		size := int(binary.BigEndian.Uint32(data[off : off+4]))
		typ := string(data[off+4 : off+8])
		if size < 8 || off+size > stsd.end {
			return nil, false, fmt.Errorf("invalid stsd entry size")
		}
		if typ == "av01" {
			config, err := av1CConfigOBUs(data, off, size)
			return config, true, err
		}
		off += size
	}
	return nil, false, nil
}

func av1CConfigOBUs(data []byte, entryStart, entrySize int) ([]byte, error) {
	const visualSampleEntryHeader = 78
	childStart := entryStart + 8 + visualSampleEntryHeader
	if childStart > entryStart+entrySize {
		return nil, fmt.Errorf("truncated av01 sample entry")
	}
	children, err := mp4Boxes(data, childStart, entryStart+entrySize, 8)
	if err != nil {
		return nil, err
	}
	av1C := findMP4Box(children, "av1C")
	if av1C == nil || av1C.payload+4 > av1C.end {
		return nil, nil
	}
	return append([]byte(nil), data[av1C.payload+4:av1C.end]...), nil
}

func hasOBUType(data []byte, typ OBUType) bool {
	obus, err := ParseOBUs(data)
	if err != nil {
		return false
	}
	for _, obu := range obus {
		if obu.Type == typ {
			return true
		}
	}
	return false
}

type mp4STSCEntry struct {
	firstChunk      int
	samplesPerChunk int
}

func extractMP4Samples(data []byte, stbl *mp4Box) ([]IVFFrame, error) {
	stsz, err := findMP4Path(data, *stbl, "stsz")
	if err != nil || stsz == nil {
		return nil, fmt.Errorf("MP4 track has no stsz")
	}
	sizeP := stsz.payload
	if sizeP+12 > stsz.end {
		return nil, fmt.Errorf("truncated stsz")
	}
	constantSize := int(binary.BigEndian.Uint32(data[sizeP+4 : sizeP+8]))
	sampleCount := int(binary.BigEndian.Uint32(data[sizeP+8 : sizeP+12]))
	sizes := make([]int, sampleCount)
	if constantSize != 0 {
		for i := range sizes {
			sizes[i] = constantSize
		}
	} else {
		off := sizeP + 12
		if off+4*sampleCount > stsz.end {
			return nil, fmt.Errorf("truncated stsz sample sizes")
		}
		for i := range sizes {
			sizes[i] = int(binary.BigEndian.Uint32(data[off : off+4]))
			off += 4
		}
	}

	stsc, err := findMP4Path(data, *stbl, "stsc")
	if err != nil || stsc == nil {
		return nil, fmt.Errorf("MP4 track has no stsc")
	}
	entries, err := parseSTSC(data, stsc)
	if err != nil {
		return nil, err
	}
	chunks, err := parseMP4Chunks(data, stbl)
	if err != nil {
		return nil, err
	}
	pts, _ := parseMP4STTS(data, stbl, sampleCount)

	frames := make([]IVFFrame, 0, sampleCount)
	sampleIndex := 0
	for chunkIndex, chunkOffset := range chunks {
		perChunk, err := samplesInChunk(entries, chunkIndex+1)
		if err != nil {
			return nil, err
		}
		offset := int(chunkOffset)
		for j := 0; j < perChunk && sampleIndex < sampleCount; j++ {
			size := sizes[sampleIndex]
			if size < 0 || offset+size > len(data) {
				return nil, fmt.Errorf("MP4 sample %d exceeds file", sampleIndex)
			}
			payload := append([]byte(nil), data[offset:offset+size]...)
			timestamp := uint64(sampleIndex)
			if sampleIndex < len(pts) {
				timestamp = pts[sampleIndex]
			}
			frames = append(frames, IVFFrame{Index: sampleIndex, PTS: timestamp, Data: payload})
			offset += size
			sampleIndex++
		}
	}
	if sampleIndex != sampleCount {
		return nil, fmt.Errorf("MP4 sample table yielded %d of %d samples", sampleIndex, sampleCount)
	}
	return frames, nil
}

func parseMP4STTS(data []byte, stbl *mp4Box, sampleCount int) ([]uint64, error) {
	stts, err := findMP4Path(data, *stbl, "stts")
	if err != nil || stts == nil {
		return nil, err
	}
	p := stts.payload
	if p+8 > stts.end {
		return nil, fmt.Errorf("truncated stts")
	}
	entryCount := int(binary.BigEndian.Uint32(data[p+4 : p+8]))
	p += 8
	if p+8*entryCount > stts.end {
		return nil, fmt.Errorf("truncated stts entries")
	}
	pts := make([]uint64, 0, sampleCount)
	var tick uint64
	for range entryCount {
		count := int(binary.BigEndian.Uint32(data[p : p+4]))
		duration := uint64(binary.BigEndian.Uint32(data[p+4 : p+8]))
		p += 8
		for range count {
			if len(pts) >= sampleCount {
				break
			}
			pts = append(pts, tick)
			tick += duration
		}
	}
	return pts, nil
}

func parseSTSC(data []byte, stsc *mp4Box) ([]mp4STSCEntry, error) {
	p := stsc.payload
	if p+8 > stsc.end {
		return nil, fmt.Errorf("truncated stsc")
	}
	count := int(binary.BigEndian.Uint32(data[p+4 : p+8]))
	p += 8
	if p+12*count > stsc.end {
		return nil, fmt.Errorf("truncated stsc entries")
	}
	entries := make([]mp4STSCEntry, 0, count)
	for range count {
		first := int(binary.BigEndian.Uint32(data[p : p+4]))
		perChunk := int(binary.BigEndian.Uint32(data[p+4 : p+8]))
		if first <= 0 || perChunk <= 0 {
			return nil, fmt.Errorf("invalid stsc entry")
		}
		entries = append(entries, mp4STSCEntry{firstChunk: first, samplesPerChunk: perChunk})
		p += 12
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("empty stsc")
	}
	return entries, nil
}

func parseMP4Chunks(data []byte, stbl *mp4Box) ([]uint64, error) {
	stco, err := findMP4Path(data, *stbl, "stco")
	if err != nil {
		return nil, err
	}
	if stco != nil {
		p := stco.payload
		if p+8 > stco.end {
			return nil, fmt.Errorf("truncated stco")
		}
		count := int(binary.BigEndian.Uint32(data[p+4 : p+8]))
		p += 8
		if p+4*count > stco.end {
			return nil, fmt.Errorf("truncated stco entries")
		}
		chunks := make([]uint64, count)
		for i := range chunks {
			chunks[i] = uint64(binary.BigEndian.Uint32(data[p : p+4]))
			p += 4
		}
		return chunks, nil
	}
	co64, err := findMP4Path(data, *stbl, "co64")
	if err != nil || co64 == nil {
		return nil, fmt.Errorf("MP4 track has no stco/co64")
	}
	p := co64.payload
	if p+8 > co64.end {
		return nil, fmt.Errorf("truncated co64")
	}
	count := int(binary.BigEndian.Uint32(data[p+4 : p+8]))
	p += 8
	if p+8*count > co64.end {
		return nil, fmt.Errorf("truncated co64 entries")
	}
	chunks := make([]uint64, count)
	for i := range chunks {
		chunks[i] = binary.BigEndian.Uint64(data[p : p+8])
		p += 8
	}
	return chunks, nil
}

func samplesInChunk(entries []mp4STSCEntry, chunk int) (int, error) {
	selected := -1
	for i := range entries {
		if entries[i].firstChunk <= chunk {
			selected = i
		} else {
			break
		}
	}
	if selected < 0 {
		return 0, fmt.Errorf("chunk %d has no stsc entry", chunk)
	}
	return entries[selected].samplesPerChunk, nil
}
