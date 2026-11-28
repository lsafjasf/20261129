package fmp4

import "encoding/binary"

const (
	tfhdBaseDataOffset        = 0x000001
	tfhdSampleDescription     = 0x000002
	tfhdDefaultSampleDuration = 0x000008
	tfhdDefaultSampleSize     = 0x000010
	tfhdDefaultSampleFlags    = 0x000020

	trunDataOffset      = 0x000001
	trunFirstSampleFlag = 0x000004
	trunSampleDuration  = 0x000100
	trunSampleSize      = 0x000200
	trunSampleFlags     = 0x000400
	trunSampleCTO       = 0x000800
)

type moofInfo struct {
	sequence   uint32
	seqOffset  int
	tracks     []trackFragment
	totalBytes uint64
}

type trackFragment struct {
	trackID               uint32
	tfhdOffset            int
	defaultSampleSize     uint32
	defaultSampleDuration uint32
	baseDecodeTime        uint64
	tfdtOffset            int
	hasTFDT               bool
	sampleCount           uint64
	sampleBytes           uint64
	duration              uint64
}

func parseMoof(data []byte, moof box) (*moofInfo, *ValidationError) {
	info := &moofInfo{seqOffset: moof.payloadOff}
	if moof.payloadSize < 4 {
		return nil, newError(ErrMalformedBox, moof.start, "moof payload is too short")
	}

	off := moof.payloadOff
	sawMFHD := false
	for off < moof.end {
		child, err := readBox(data, off)
		if err != nil {
			return nil, err
		}
		if child.end > moof.end {
			return nil, newError(ErrMalformedBox, child.start,
				"box %q extends beyond its moof parent", child.typ)
		}
		switch child.typ {
		case "mfhd":
			if sawMFHD {
				return nil, newError(ErrMalformedBox, child.start, "duplicate mfhd")
			}
			seq, err := parseMFHD(data, child)
			if err != nil {
				return nil, err
			}
			info.sequence = seq
			info.seqOffset = child.payloadOff + 4
			sawMFHD = true
		case "traf":
			track, err := parseTraf(data, child)
			if err != nil {
				return nil, err
			}
			for i := range info.tracks {
				if info.tracks[i].trackID == track.trackID {
					return nil, newError(ErrMalformedBox, child.start,
						"duplicate traf for track %d", track.trackID)
				}
			}
			if err := addUint64(&info.totalBytes, track.sampleBytes, child.start); err != nil {
				return nil, err
			}
			info.tracks = append(info.tracks, *track)
		}
		off = child.end
	}
	if !sawMFHD {
		return nil, newError(ErrMissingMFHD, moof.start, "moof has no mfhd")
	}
	return info, nil
}

func parseMFHD(data []byte, b box) (uint32, *ValidationError) {
	if b.payloadSize < 8 {
		return 0, newError(ErrMalformedBox, b.start, "mfhd payload is too short")
	}
	if data[b.payloadOff] != 0 {
		return 0, newError(ErrMalformedBox, b.start, "unsupported mfhd version %d", data[b.payloadOff])
	}
	return binary.BigEndian.Uint32(data[b.payloadOff+4 : b.payloadOff+8]), nil
}

func parseTraf(data []byte, b box) (*trackFragment, *ValidationError) {
	track := &trackFragment{tfhdOffset: b.start}
	sawTFHD := false
	off := b.payloadOff
	for off < b.end {
		child, err := readBox(data, off)
		if err != nil {
			return nil, err
		}
		if child.end > b.end {
			return nil, newError(ErrMalformedBox, child.start,
				"box %q extends beyond its traf parent", child.typ)
		}
		switch child.typ {
		case "tfhd":
			if sawTFHD {
				return nil, newError(ErrMalformedBox, child.start, "duplicate tfhd")
			}
			if err := parseTFHD(data, child, track); err != nil {
				return nil, err
			}
			sawTFHD = true
		case "tfdt":
			if !track.hasTFDT {
				base, off, err := parseTFDT(data, child)
				if err != nil {
					return nil, err
				}
				track.baseDecodeTime = base
				track.tfdtOffset = off
				track.hasTFDT = true
			} else {
				return nil, newError(ErrMalformedBox, child.start, "duplicate tfdt")
			}
		case "trun":
			if err := parseTRUN(data, child, track); err != nil {
				return nil, err
			}
		}
		off = child.end
	}
	if !sawTFHD {
		return nil, newError(ErrMissingTFHD, b.start, "traf has no tfhd")
	}
	if track.sampleCount > 0 && !track.hasTFDT {
		return nil, newError(ErrMissingTFDT, b.start,
			"track %d has samples but no tfdt", track.trackID).withTrack(track.trackID)
	}
	return track, nil
}

func parseTFHD(data []byte, b box, track *trackFragment) *ValidationError {
	if b.payloadSize < 8 {
		return newError(ErrMalformedBox, b.start, "tfhd payload is too short")
	}
	flags := binary.BigEndian.Uint32(data[b.payloadOff:b.payloadOff+4]) & 0x00ffffff
	track.trackID = binary.BigEndian.Uint32(data[b.payloadOff+4 : b.payloadOff+8])
	cursor := b.payloadOff + 8

	read := func(size int, dst *uint64) bool {
		if cursor+size > b.end {
			return false
		}
		switch size {
		case 4:
			*dst = uint64(binary.BigEndian.Uint32(data[cursor : cursor+4]))
		case 8:
			*dst = binary.BigEndian.Uint64(data[cursor : cursor+8])
		}
		cursor += size
		return true
	}

	var value uint64
	if flags&tfhdBaseDataOffset != 0 {
		if !read(8, &value) {
			return newError(ErrMalformedBox, b.start, "tfhd base_data_offset is truncated")
		}
	}
	if flags&tfhdSampleDescription != 0 {
		if !read(4, &value) {
			return newError(ErrMalformedBox, b.start, "tfhd sample_description_index is truncated")
		}
	}
	if flags&tfhdDefaultSampleDuration != 0 {
		if !read(4, &value) {
			return newError(ErrMalformedBox, b.start, "tfhd default_sample_duration is truncated")
		}
		track.defaultSampleDuration = uint32(value)
	}
	if flags&tfhdDefaultSampleSize != 0 {
		if !read(4, &value) {
			return newError(ErrMalformedBox, b.start, "tfhd default_sample_size is truncated")
		}
		track.defaultSampleSize = uint32(value)
	}
	if flags&tfhdDefaultSampleFlags != 0 {
		if !read(4, &value) {
			return newError(ErrMalformedBox, b.start, "tfhd default_sample_flags is truncated")
		}
	}
	return nil
}

func parseTFDT(data []byte, b box) (uint64, int, *ValidationError) {
	if b.payloadSize < 8 {
		return 0, b.start, newError(ErrMalformedBox, b.start, "tfdt payload is too short")
	}
	version := data[b.payloadOff]
	switch version {
	case 0:
		if b.payloadSize < 8 {
			return 0, b.start, newError(ErrMalformedBox, b.start, "tfdt version 0 payload is too short")
		}
		return uint64(binary.BigEndian.Uint32(data[b.payloadOff+4 : b.payloadOff+8])), b.payloadOff + 4, nil
	case 1:
		if b.payloadSize < 12 {
			return 0, b.start, newError(ErrMalformedBox, b.start, "tfdt version 1 payload is too short")
		}
		return binary.BigEndian.Uint64(data[b.payloadOff+4 : b.payloadOff+12]), b.payloadOff + 4, nil
	default:
		return 0, b.start, newError(ErrMalformedBox, b.start, "unsupported tfdt version %d", version)
	}
}
