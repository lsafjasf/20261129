package cenc

import (
	"fmt"
)

type fragmentHeader struct {
	TrackID           uint32
	BaseDataOffset    int64
	DefaultSampleSize uint32
}

type runSample struct {
	Size uint32
}

type sampleRun struct {
	DataOffsetSet bool
	DataOffset    int32
	Samples       []runSample
}

func parseFragment(file *File, moof *boxNode) error {
	for _, traf := range moof.Children {
		if traf.Type != "traf" {
			continue
		}
		if err := parseTraf(file, moof, traf); err != nil {
			return err
		}
	}
	return nil
}

func parseTraf(file *File, moof, traf *boxNode) error {
	tfhd := traf.child("tfhd")
	if tfhd == nil {
		return fmt.Errorf("traf at offset %d has no tfhd", traf.Start)
	}
	header, err := parseTfhd(tfhd, moof.Start)
	if err != nil {
		return err
	}
	track := file.Tracks[header.TrackID]
	if track == nil {
		return fmt.Errorf("traf references unknown track %d", header.TrackID)
	}
	group, err := fragmentSampleGroup(track, traf)
	if err != nil {
		return fmt.Errorf("traf at offset %d: %w", traf.Start, err)
	}
	var runs []*sampleRun
	trex := file.trex[header.TrackID]
	for _, child := range traf.Children {
		if child.Type == "trun" {
			run, err := parseTrun(child, header, trex)
			if err != nil {
				return err
			}
			runs = append(runs, run)
		}
	}
	if len(runs) == 0 {
		return fmt.Errorf("traf at offset %d has no trun", traf.Start)
	}
	sizes, offsets, err := sampleLocations(moof, header, runs)
	if err != nil {
		return err
	}
	params := make([]EncryptionParams, len(sizes))
	for i := range params {
		params[i] = track.DefaultEncryption
		if track.Scheme != "" && params[i].Scheme == "" {
			params[i].Scheme = track.Scheme
		}
		if group != nil {
			entry, err := groupEntryForSample(group, i)
			if err != nil {
				return fmt.Errorf("sample %d: %w", i+1, err)
			}
			if entry != nil {
				params[i] = *entry
			}
		}
	}
	infos, err := sampleEncryptionInfo(file, moof, traf, params)
	if err != nil {
		return fmt.Errorf("traf at offset %d: %w", traf.Start, err)
	}
	fragment := &Fragment{MoofOffset: moof.Start, TrackID: header.TrackID}
	for i, size := range sizes {
		sample, err := makeSample(file, header.TrackID, i+1, offsets[i], size, params[i], infos[i])
		if err != nil {
			return err
		}
		fragment.Samples = append(fragment.Samples, sample)
		file.Samples = append(file.Samples, sample)
	}
	file.Fragments = append(file.Fragments, fragment)
	return nil
}

func parseTfhd(node *boxNode, moofStart int64) (fragmentHeader, error) {
	var header fragmentHeader
	if len(node.Payload) < 8 {
		return header, fmt.Errorf("truncated tfhd at offset %d", node.Start)
	}
	flags := uint32(node.Payload[1])<<16 | uint32(node.Payload[2])<<8 | uint32(node.Payload[3])
	c := newCursor(node.Payload[4:])
	header.TrackID = c.u32()
	header.BaseDataOffset = moofStart
	if flags&0x000001 != 0 {
		offset := c.u64()
		if offset > uint64(1<<63-1) {
			return header, fmt.Errorf("tfhd base data offset overflows int64")
		}
		header.BaseDataOffset = int64(offset)
	}
	if flags&0x000002 != 0 {
		c.u32()
	}
	if flags&0x000008 != 0 {
		c.u32()
	}
	if flags&0x000010 != 0 {
		header.DefaultSampleSize = c.u32()
	}
	if flags&0x000020 != 0 {
		c.u32()
	}
	if flags&0x020000 != 0 {
		header.BaseDataOffset = moofStart
	}
	if c.err != nil {
		return header, fmt.Errorf("tfhd at offset %d: %w", node.Start, c.err)
	}
	return header, nil
}

func parseTrun(node *boxNode, header fragmentHeader, trex trexDefaults) (*sampleRun, error) {
	if len(node.Payload) < 8 {
		return nil, fmt.Errorf("truncated trun at offset %d", node.Start)
	}
	version := node.Payload[0]
	flags := uint32(node.Payload[1])<<16 | uint32(node.Payload[2])<<8 | uint32(node.Payload[3])
	c := newCursor(node.Payload[4:])
	count := c.u32()
	run := &sampleRun{}
	if flags&0x000001 != 0 {
		run.DataOffsetSet = true
		run.DataOffset = c.i32()
	}
	if flags&0x000004 != 0 {
		c.u32()
	}
	if count > 10_000_000 {
		return nil, fmt.Errorf("trun sample count %d is unreasonable", count)
	}
	for i := uint32(0); i < count; i++ {
		if flags&0x000100 != 0 {
			c.u32()
		}
		size := header.DefaultSampleSize
		if flags&0x000200 != 0 {
			size = c.u32()
		} else if size == 0 {
			size = trex.SampleSize
		}
		if flags&0x000400 != 0 {
			c.u32()
		}
		if flags&0x000800 != 0 {
			if version == 0 {
				c.i32()
			} else {
				c.u32()
			}
		}
		run.Samples = append(run.Samples, runSample{Size: size})
	}
	if c.err != nil {
		return nil, fmt.Errorf("trun at offset %d: %w", node.Start, c.err)
	}
	return run, nil
}

func sampleLocations(moof *boxNode, header fragmentHeader, runs []*sampleRun) ([]uint32, []int64, error) {
	var sizes []uint32
	var offsets []int64
	implicit := header.BaseDataOffset
	for _, run := range runs {
		pos := implicit
		if run.DataOffsetSet {
			pos = header.BaseDataOffset + int64(run.DataOffset)
		}
		for _, sample := range run.Samples {
			if sample.Size == 0 {
				return nil, nil, fmt.Errorf("sample has zero size")
			}
			if pos < 0 || pos+int64(sample.Size) < pos {
				return nil, nil, fmt.Errorf("sample offset overflows")
			}
			sizes = append(sizes, sample.Size)
			offsets = append(offsets, pos)
			pos += int64(sample.Size)
		}
		implicit = pos
	}
	if len(sizes) == 0 {
		return nil, nil, fmt.Errorf("moof has no samples")
	}
	return sizes, offsets, nil
}

func fragmentSampleGroup(track *Track, traf *boxNode) (*SampleGroup, error) {
	var entries []EncryptionParams
	var mapping []GroupMapping
	for _, child := range traf.Children {
		switch child.Type {
		case "sgpd":
			groupingType, parsed, err := parseSgpd(child, track.Scheme)
			if err != nil {
				return nil, err
			}
			if groupingType == "seig" {
				entries = parsed
			}
		case "sbgp":
			group, err := parseSbgp(child)
			if err != nil {
				return nil, err
			}
			if group.GroupingType == "seig" {
				mapping = group.Mapping
			}
		}
	}
	trackGroup := track.SampleGroups["seig"]
	if len(entries) == 0 && trackGroup != nil {
		entries = trackGroup.Entries
	}
	if len(mapping) == 0 && trackGroup != nil {
		mapping = trackGroup.Mapping
	}
	if len(entries) == 0 && len(mapping) == 0 {
		return nil, nil
	}
	return &SampleGroup{GroupingType: "seig", Entries: entries, Mapping: mapping}, nil
}

func groupEntryForSample(group *SampleGroup, sample int) (*EncryptionParams, error) {
	if len(group.Mapping) == 0 {
		return nil, nil
	}
	ordinal := 0
	for _, mapping := range group.Mapping {
		if sample < ordinal+int(mapping.SampleCount) {
			if mapping.Index == 0 {
				return nil, nil
			}
			if mapping.Index > uint32(len(group.Entries)) {
				return nil, fmt.Errorf("sbgp entry index %d exceeds %d seig entries", mapping.Index, len(group.Entries))
			}
			entry := group.Entries[mapping.Index-1]
			return &entry, nil
		}
		ordinal += int(mapping.SampleCount)
	}
	if sample >= ordinal {
		return nil, nil
	}
	return nil, nil
}
