package cenc

import (
	"encoding/binary"
	"fmt"
)

const (
	schemeCENC = "cenc"
	schemeCENS = "cens"
	schemeCBC1 = "cbc1"
	schemeCBCS = "cbcs"
)

type trexDefaults struct {
	SampleDescriptionIndex uint32
	SampleDuration         uint32
	SampleSize             uint32
	SampleFlags            uint32
}

func Parse(data []byte) (*File, error) {
	root, err := parseBoxTree(data)
	if err != nil {
		return nil, fmt.Errorf("parse ISO BMFF: %w", err)
	}
	file := &File{
		Data: data, Tracks: make(map[uint32]*Track),
		trex: make(map[uint32]trexDefaults),
	}
	var moov *boxNode
	for _, top := range root.Children {
		if top.Type == "moov" {
			moov = top
			if err := parseMovie(file, top); err != nil {
				return nil, err
			}
		}
	}
	if len(file.Tracks) == 0 {
		return nil, fmt.Errorf("no tracks found in moov")
	}
	for _, top := range root.Children {
		if top.Type == "moof" {
			if err := parseFragment(file, top); err != nil {
				return nil, err
			}
		}
	}
	if len(file.Samples) == 0 {
		if err := parseNonFragmentedSamples(file, moov); err != nil {
			return nil, err
		}
	}
	if len(file.Samples) == 0 {
		return nil, fmt.Errorf("no encrypted samples found")
	}
	return file, nil
}

func parseMovie(file *File, moov *boxNode) error {
	if mvex := moov.child("mvex"); mvex != nil {
		for _, child := range mvex.Children {
			if child.Type == "trex" {
				if err := parseTrex(file, child); err != nil {
					return err
				}
			}
		}
	}
	for _, trak := range moov.Children {
		if trak.Type != "trak" {
			continue
		}
		track := &Track{SampleGroups: make(map[string]*SampleGroup)}
		if tkhd := trak.child("tkhd"); tkhd != nil {
			id, err := parseTrackID(tkhd.Payload)
			if err != nil {
				return err
			}
			track.ID = id
		}
		if track.ID == 0 {
			return fmt.Errorf("trak at offset %d has no track ID", trak.Start)
		}
		if mdia := trak.child("mdia"); mdia != nil {
			if minf := mdia.child("minf"); minf != nil {
				if stbl := minf.child("stbl"); stbl != nil {
					if err := parseTrackEncryption(file, track, stbl); err != nil {
						return err
					}
					if err := parseTrackSampleGroups(track, stbl); err != nil {
						return err
					}
				}
			}
		}
		file.Tracks[track.ID] = track
	}
	return nil
}

func parseTrackID(payload []byte) (uint32, error) {
	if len(payload) < 4 {
		return 0, fmt.Errorf("truncated tkhd")
	}
	version := payload[0]
	var off int
	if version == 1 {
		off = 4 + 8 + 8
	} else {
		off = 4 + 4 + 4
	}
	if off+4 > len(payload) {
		return 0, fmt.Errorf("truncated tkhd track ID")
	}
	return binary.BigEndian.Uint32(payload[off : off+4]), nil
}

func parseTrackEncryption(file *File, track *Track, stbl *boxNode) error {
	stsd := stbl.child("stsd")
	if stsd == nil {
		return nil
	}
	var tenc, schm *boxNode
	walkBoxes(stsd, func(n *boxNode) {
		if n.Type == "tenc" && tenc == nil {
			tenc = n
		}
		if n.Type == "schm" && schm == nil {
			schm = n
		}
	})
	if schm != nil {
		scheme, err := parseScheme(schm.Payload)
		if err != nil {
			return err
		}
		track.Scheme = scheme
	}
	if track.Scheme == "" {
		track.Scheme = schemeCENC
	}
	if tenc == nil {
		return nil
	}
	params, err := parseTenc(tenc.Payload, track.Scheme)
	if err != nil {
		return fmt.Errorf("tenc at offset %d: %w", tenc.Start, err)
	}
	track.DefaultEncryption = params
	track.HasEncryption = true
	if params.IsProtected {
		keyIndexFor(file, params.KID)
	}
	return nil
}

func parseTrex(file *File, node *boxNode) error {
	if len(node.Payload) < 24 {
		return fmt.Errorf("truncated trex at offset %d", node.Start)
	}
	body := node.Payload[4:]
	c := newCursor(body)
	trackID := c.u32()
	defaults := trexDefaults{
		SampleDescriptionIndex: c.u32(),
		SampleDuration:         c.u32(),
		SampleSize:             c.u32(),
		SampleFlags:            c.u32(),
	}
	if c.err != nil {
		return fmt.Errorf("trex at offset %d: %w", node.Start, c.err)
	}
	file.trex[trackID] = defaults
	return nil
}

func parseScheme(payload []byte) (string, error) {
	if len(payload) < 12 {
		return "", fmt.Errorf("truncated schm")
	}
	return string(payload[4:8]), nil
}

func parseTenc(payload []byte, scheme string) (EncryptionParams, error) {
	params := EncryptionParams{Scheme: scheme}
	if len(payload) < 24 {
		return params, fmt.Errorf("truncated tenc payload")
	}
	version := payload[0]
	body := payload[4:]
	if len(body) < 20 {
		return params, fmt.Errorf("truncated tenc body")
	}
	if version > 0 {
		params.CryptByteBlock = body[1] >> 4
		params.SkipByteBlock = body[1] & 0x0f
	}
	params.IsProtected = body[2] != 0
	params.IVSize = body[3]
	copy(params.KID[:], body[4:20])
	if params.IsProtected && params.IVSize == 0 {
		if len(body) < 21 {
			return params, fmt.Errorf("missing tenc constant IV size")
		}
		n := int(body[20])
		if n != 8 && n != 16 {
			return params, fmt.Errorf("invalid tenc constant IV size %d", n)
		}
		if len(body) < 21+n {
			return params, fmt.Errorf("truncated tenc constant IV")
		}
		params.ConstantIV = append([]byte(nil), body[21:21+n]...)
	}
	if params.IVSize != 0 && params.IVSize != 8 && params.IVSize != 16 {
		return params, fmt.Errorf("invalid tenc IV size %d", params.IVSize)
	}
	return params, nil
}

func parseTrackSampleGroups(track *Track, stbl *boxNode) error {
	entriesByType := make(map[string][]EncryptionParams)
	var mappings []*SampleGroup
	for _, child := range stbl.Children {
		switch child.Type {
		case "sgpd":
			groupingType, entries, err := parseSgpd(child, track.Scheme)
			if err != nil {
				return err
			}
			if groupingType == "seig" {
				entriesByType[groupingType] = entries
			}
		case "sbgp":
			mapping, err := parseSbgp(child)
			if err != nil {
				return err
			}
			if mapping.GroupingType == "seig" {
				mappings = append(mappings, mapping)
			}
		}
	}
	if entries, ok := entriesByType["seig"]; ok {
		group := &SampleGroup{GroupingType: "seig", Entries: entries}
		if len(mappings) > 0 {
			group.Mapping = mappings[0].Mapping
		}
		track.SampleGroups["seig"] = group
	}
	return nil
}

func parseSgpd(node *boxNode, scheme string) (string, []EncryptionParams, error) {
	if len(node.Payload) < 8 {
		return "", nil, fmt.Errorf("truncated sgpd at offset %d", node.Start)
	}
	version := node.Payload[0]
	body := node.Payload[4:]
	c := newCursor(body)
	groupingType := fourCC(c.u32())
	var defaultLength uint32
	if version == 1 {
		defaultLength = c.u32()
	}
	if version >= 2 {
		defaultLength = c.u32()
		c.u32() // default_sample_description_index
	}
	entryCount := c.u32()
	if c.err != nil {
		return "", nil, fmt.Errorf("sgpd at offset %d: %w", node.Start, c.err)
	}
	if entryCount > 10_000_000 {
		return "", nil, fmt.Errorf("sgpd entry count %d is unreasonable", entryCount)
	}
	var entries []EncryptionParams
	for i := uint32(0); i < entryCount; i++ {
		length := defaultLength
		if version == 1 && length == 0 {
			length = c.u32()
		}
		start := c.off
		if groupingType != "seig" {
			if length > uint32(c.remaining()) {
				return "", nil, fmt.Errorf("sgpd entry %d exceeds box", i)
			}
			c.skip(int(length))
			continue
		}
		params, _, err := parseSeigEntry(c, scheme)
		if err != nil {
			return "", nil, fmt.Errorf("seig entry %d: %w", i, err)
		}
		if length != 0 && uint32(c.off-start) != length {
			return "", nil, fmt.Errorf("seig entry %d has size %d, declared %d", i, c.off-start, length)
		}
		entries = append(entries, params)
	}
	if c.err != nil {
		return "", nil, fmt.Errorf("sgpd at offset %d: %w", node.Start, c.err)
	}
	return groupingType, entries, nil
}

func parseSeigEntry(c *cursor, scheme string) (EncryptionParams, int, error) {
	start := c.off
	if c.remaining() < 3 {
		return EncryptionParams{}, 0, fmt.Errorf("truncated entry")
	}
	flags := c.u8()
	useMultiKey := flags&0x80 != 0
	extendedPattern := flags&0x40 != 0
	pattern := c.u8()
	params := EncryptionParams{Scheme: scheme}
	if extendedPattern {
		params.CryptByteBlock = uint8(c.u32())
		params.SkipByteBlock = uint8(c.u32())
	} else {
		params.CryptByteBlock = pattern >> 4
		params.SkipByteBlock = pattern & 0x0f
	}
	params.IsProtected = c.u8() != 0
	if useMultiKey {
		count := c.u16()
		for i := uint16(0); i < count; i++ {
			ivSize := c.u8()
			kid := c.bytes(16)
			if i == 0 && kid != nil {
				copy(params.KID[:], kid)
				params.IVSize = ivSize
			}
			if ivSize == 0 {
				constSize := c.u8()
				constIV := c.bytes(int(constSize))
				if i == 0 && params.IsProtected {
					params.ConstantIV = append([]byte(nil), constIV...)
				}
			}
		}
		if c.err != nil {
			return params, 0, c.err
		}
		return params, c.off - start, nil
	}
	params.IVSize = c.u8()
	kid := c.bytes(16)
	if kid == nil {
		return params, 0, c.err
	}
	copy(params.KID[:], kid)
	if params.IsProtected && params.IVSize == 0 {
		n := int(c.u8())
		if n != 8 && n != 16 {
			return params, 0, fmt.Errorf("invalid constant IV size %d", n)
		}
		params.ConstantIV = append([]byte(nil), c.bytes(n)...)
	}
	if c.err != nil {
		return params, 0, c.err
	}
	if params.IVSize != 0 && params.IVSize != 8 && params.IVSize != 16 {
		return params, 0, fmt.Errorf("invalid IV size %d", params.IVSize)
	}
	return params, c.off - start, nil
}

func parseSbgp(node *boxNode) (*SampleGroup, error) {
	if len(node.Payload) < 12 {
		return nil, fmt.Errorf("truncated sbgp at offset %d", node.Start)
	}
	version := node.Payload[0]
	c := newCursor(node.Payload[4:])
	groupingType := fourCC(c.u32())
	if version == 1 {
		c.u32()
	}
	count := c.u32()
	if count > 10_000_000 {
		return nil, fmt.Errorf("sbgp entry count %d is unreasonable", count)
	}
	group := &SampleGroup{GroupingType: groupingType}
	for i := uint32(0); i < count; i++ {
		group.Mapping = append(group.Mapping, GroupMapping{
			SampleCount: c.u32(),
			Index:       c.u32(),
		})
	}
	if c.err != nil {
		return nil, fmt.Errorf("sbgp at offset %d: %w", node.Start, c.err)
	}
	return group, nil
}

func fourCC(v uint32) string {
	return string([]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}

func keyIndexFor(file *File, kid KeyID) int {
	for i, existing := range file.KeyIDs {
		if existing == kid {
			return i + 1
		}
	}
	file.KeyIDs = append(file.KeyIDs, kid)
	return len(file.KeyIDs)
}
