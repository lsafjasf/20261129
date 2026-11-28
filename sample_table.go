package cenc

import "fmt"

type stscEntry struct {
	FirstChunk      uint32
	SamplesPerChunk uint32
}

func parseNonFragmentedSamples(file *File, moov *boxNode) error {
	if moov == nil {
		return nil
	}
	for _, trak := range moov.Children {
		if trak.Type != "trak" {
			continue
		}
		track, err := trackFromTrak(file, trak)
		if err != nil {
			return err
		}
		stbl := trackStbl(trak)
		if stbl == nil {
			continue
		}
		offsets, sizes, err := sampleTableLocations(stbl)
		if err != nil {
			return fmt.Errorf("track %d: %w", track.ID, err)
		}
		if len(sizes) == 0 {
			continue
		}
		params := make([]EncryptionParams, len(sizes))
		for i := range params {
			params[i] = track.DefaultEncryption
			if params[i].Scheme == "" {
				params[i].Scheme = track.Scheme
			}
			if group := track.SampleGroups["seig"]; group != nil {
				entry, err := groupEntryForSample(group, i)
				if err != nil {
					return fmt.Errorf("track %d sample %d: %w", track.ID, i+1, err)
				}
				if entry != nil {
					params[i] = *entry
				}
			}
		}
		infos, err := sampleEncryptionInfo(file, stbl, stbl, params)
		if err != nil {
			return fmt.Errorf("track %d stbl: %w", track.ID, err)
		}
		if err := appendTrackSamples(file, track, offsets, sizes, infos); err != nil {
			return fmt.Errorf("track %d: %w", track.ID, err)
		}
	}
	return nil
}

func trackFromTrak(file *File, trak *boxNode) (*Track, error) {
	tkhd := trak.child("tkhd")
	if tkhd == nil {
		return nil, fmt.Errorf("trak at offset %d has no tkhd", trak.Start)
	}
	id, err := parseTrackID(tkhd.Payload)
	if err != nil {
		return nil, err
	}
	track := file.Tracks[id]
	if track == nil {
		return nil, fmt.Errorf("track %d was not initialized", id)
	}
	return track, nil
}

func trackStbl(trak *boxNode) *boxNode {
	mdia := trak.child("mdia")
	if mdia == nil {
		return nil
	}
	minf := mdia.child("minf")
	if minf == nil {
		return nil
	}
	return minf.child("stbl")
}

func sampleTableLocations(stbl *boxNode) ([]int64, []uint32, error) {
	sizes, err := parseSampleSizes(stbl)
	if err != nil {
		return nil, nil, err
	}
	chunks, err := parseChunkOffsets(stbl)
	if err != nil {
		return nil, nil, err
	}
	stsc, err := parseStsc(stbl)
	if err != nil {
		return nil, nil, err
	}
	return expandSampleOffsets(sizes, chunks, stsc)
}

func parseSampleSizes(stbl *boxNode) ([]uint32, error) {
	if node := stbl.child("stsz"); node != nil {
		return parseStsz(node)
	}
	if node := stbl.child("stz2"); node != nil {
		return parseStz2(node)
	}
	return nil, fmt.Errorf("stbl has neither stsz nor stz2")
}

func parseStsz(node *boxNode) ([]uint32, error) {
	if len(node.Payload) < 12 {
		return nil, fmt.Errorf("truncated stsz at offset %d", node.Start)
	}
	c := newCursor(node.Payload[4:])
	fixedSize := c.u32()
	count := c.u32()
	if c.err != nil {
		return nil, fmt.Errorf("stsz at offset %d: %w", node.Start, c.err)
	}
	if count > 10_000_000 {
		return nil, fmt.Errorf("stsz sample count %d is unreasonable", count)
	}
	sizes := make([]uint32, count)
	for i := range sizes {
		sizes[i] = fixedSize
		if fixedSize == 0 {
			sizes[i] = c.u32()
		}
	}
	if c.err != nil {
		return nil, fmt.Errorf("stsz at offset %d: %w", node.Start, c.err)
	}
	return sizes, nil
}

func parseStz2(node *boxNode) ([]uint32, error) {
	if len(node.Payload) < 12 {
		return nil, fmt.Errorf("truncated stz2 at offset %d", node.Start)
	}
	fieldSize := node.Payload[7]
	c := newCursor(node.Payload[8:])
	count := c.u32()
	if c.err != nil {
		return nil, fmt.Errorf("stz2 at offset %d: %w", node.Start, c.err)
	}
	if fieldSize != 4 && fieldSize != 8 && fieldSize != 16 {
		return nil, fmt.Errorf("unsupported stz2 field size %d", fieldSize)
	}
	if count > 10_000_000 {
		return nil, fmt.Errorf("stz2 sample count %d is unreasonable", count)
	}
	sizes := make([]uint32, count)
	for i := 0; i < int(count); i++ {
		switch fieldSize {
		case 4:
			value := c.u8()
			sizes[i] = uint32(value >> 4)
			if i+1 < int(count) {
				i++
				sizes[i] = uint32(value & 0x0f)
			}
		case 8:
			sizes[i] = uint32(c.u8())
		case 16:
			sizes[i] = uint32(c.u16())
		}
	}
	if c.err != nil {
		return nil, fmt.Errorf("stz2 at offset %d: %w", node.Start, c.err)
	}
	return sizes, nil
}

func parseChunkOffsets(stbl *boxNode) ([]int64, error) {
	if node := stbl.child("stco"); node != nil {
		return parseStco(node)
	}
	if node := stbl.child("co64"); node != nil {
		return parseCo64(node)
	}
	return nil, fmt.Errorf("stbl has neither stco nor co64")
}

func parseStco(node *boxNode) ([]int64, error) {
	if len(node.Payload) < 8 {
		return nil, fmt.Errorf("truncated stco at offset %d", node.Start)
	}
	c := newCursor(node.Payload[4:])
	count := c.u32()
	if count > 10_000_000 {
		return nil, fmt.Errorf("stco entry count %d is unreasonable", count)
	}
	offsets := make([]int64, count)
	for i := range offsets {
		offsets[i] = int64(c.u32())
	}
	if c.err != nil {
		return nil, fmt.Errorf("stco at offset %d: %w", node.Start, c.err)
	}
	return offsets, nil
}

func parseCo64(node *boxNode) ([]int64, error) {
	if len(node.Payload) < 8 {
		return nil, fmt.Errorf("truncated co64 at offset %d", node.Start)
	}
	c := newCursor(node.Payload[4:])
	count := c.u32()
	if count > 10_000_000 {
		return nil, fmt.Errorf("co64 entry count %d is unreasonable", count)
	}
	offsets := make([]int64, count)
	for i := range offsets {
		value := c.u64()
		if value > uint64(1<<63-1) {
			return nil, fmt.Errorf("co64 offset overflows int64")
		}
		offsets[i] = int64(value)
	}
	if c.err != nil {
		return nil, fmt.Errorf("co64 at offset %d: %w", node.Start, c.err)
	}
	return offsets, nil
}

func parseStsc(stbl *boxNode) ([]stscEntry, error) {
	node := stbl.child("stsc")
	if node == nil {
		return nil, fmt.Errorf("stbl has no stsc")
	}
	if len(node.Payload) < 8 {
		return nil, fmt.Errorf("truncated stsc at offset %d", node.Start)
	}
	c := newCursor(node.Payload[4:])
	count := c.u32()
	if count > 10_000_000 {
		return nil, fmt.Errorf("stsc entry count %d is unreasonable", count)
	}
	entries := make([]stscEntry, count)
	for i := range entries {
		entries[i] = stscEntry{
			FirstChunk:      c.u32(),
			SamplesPerChunk: c.u32(),
		}
		c.u32()
	}
	if c.err != nil {
		return nil, fmt.Errorf("stsc at offset %d: %w", node.Start, c.err)
	}
	if len(entries) == 0 || entries[0].FirstChunk != 1 {
		return nil, fmt.Errorf("stsc must start at chunk 1")
	}
	return entries, nil
}

func expandSampleOffsets(sizes []uint32, chunks []int64, stsc []stscEntry) ([]int64, []uint32, error) {
	offsets := make([]int64, 0, len(sizes))
	stscIndex := 0
	sample := 0
	for chunkIndex := 1; chunkIndex <= len(chunks); chunkIndex++ {
		for stscIndex+1 < len(stsc) && int(stsc[stscIndex+1].FirstChunk) <= chunkIndex {
			stscIndex++
		}
		perChunk := int(stsc[stscIndex].SamplesPerChunk)
		chunkOffset := chunks[chunkIndex-1]
		for i := 0; i < perChunk && sample < len(sizes); i++ {
			if chunkOffset < 0 || chunkOffset+int64(sizes[sample]) < chunkOffset {
				return nil, nil, fmt.Errorf("sample %d offset overflows", sample+1)
			}
			offsets = append(offsets, chunkOffset)
			chunkOffset += int64(sizes[sample])
			sample++
		}
		if sample == len(sizes) {
			break
		}
	}
	if sample != len(sizes) {
		return nil, nil, fmt.Errorf("chunk table covers %d of %d samples", sample, len(sizes))
	}
	return offsets, sizes, nil
}
