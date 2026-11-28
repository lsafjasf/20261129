package cmafswitch

import (
	"encoding/binary"
	"fmt"
)

// ParseInit parses a CMAF initialization fragment (typically ftyp + moov).
// Exactly one video track is required; audio tracks and other media tracks are
// ignored. The returned track is the decoder state that a later moof relies on.
func ParseInit(data []byte) (InitInfo, error) {
	if len(data) == 0 {
		return InitInfo{}, fmt.Errorf("empty init fragment")
	}

	info := InitInfo{Size: int64(len(data)), SHA256: hashHex(data)}
	top, err := topLevelBoxes(data)
	if err != nil {
		return InitInfo{}, fmt.Errorf("parse init fragment: %w", err)
	}

	var moov *box
	for i := range top {
		switch top[i].typ {
		case "ftyp":
			if err := parseFtyp(top[i], &info); err != nil {
				return InitInfo{}, err
			}
		case "moov":
			if moov != nil {
				return InitInfo{}, fmt.Errorf("init fragment has multiple moov boxes")
			}
			moov = &top[i]
		}
	}
	if moov == nil {
		return InitInfo{}, fmt.Errorf("init fragment has no moov box")
	}

	track, err := selectVideoTrack(*moov)
	if err != nil {
		return InitInfo{}, err
	}
	info.Track = track
	return info, nil
}

func parseFtyp(ftyp box, info *InitInfo) error {
	payload := ftyp.payload()
	if len(payload) < 8 {
		return fmt.Errorf("ftyp at offset %d is too short", ftyp.start)
	}
	info.MajorBrand = string(payload[:4])
	for off := 8; off+4 <= len(payload); off += 4 {
		info.CompatibleBrands = append(info.CompatibleBrands, string(payload[off:off+4]))
	}
	return nil
}

func selectVideoTrack(moov box) (TrackInfo, error) {
	traks, err := moov.children()
	if err != nil {
		return TrackInfo{}, err
	}

	var found []TrackInfo
	for _, box := range traks {
		if box.typ != "trak" {
			continue
		}
		track, err := parseTrak(box)
		if err != nil {
			return TrackInfo{}, err
		}
		if track.Handler == "vide" {
			found = append(found, track)
		}
	}
	if len(found) == 0 {
		return TrackInfo{}, fmt.Errorf("init fragment has no video track")
	}
	if len(found) > 1 {
		return TrackInfo{}, fmt.Errorf("init fragment has %d video tracks; CMAF video switching requires one", len(found))
	}
	return found[0], nil
}

func parseTrak(trak box) (TrackInfo, error) {
	tkhd, err := requiredChild(trak, "tkhd")
	if err != nil {
		return TrackInfo{}, err
	}
	trackID, display, err := parseTkhd(tkhd)
	if err != nil {
		return TrackInfo{}, err
	}

	mdia, err := requiredChild(trak, "mdia")
	if err != nil {
		return TrackInfo{}, err
	}
	hdlr, err := requiredChild(mdia, "hdlr")
	if err != nil {
		return TrackInfo{}, err
	}
	handler, err := parseHdlr(hdlr)
	if err != nil {
		return TrackInfo{}, err
	}
	mdhd, err := requiredChild(mdia, "mdhd")
	if err != nil {
		return TrackInfo{}, err
	}
	timescale, err := parseMdhd(mdhd)
	if err != nil {
		return TrackInfo{}, err
	}
	if handler != "vide" {
		return TrackInfo{
			ID:        trackID,
			Handler:   handler,
			Timescale: timescale,
		}, nil
	}

	minf, err := requiredChild(mdia, "minf")
	if err != nil {
		return TrackInfo{}, err
	}
	stbl, err := requiredChild(minf, "stbl")
	if err != nil {
		return TrackInfo{}, err
	}
	stsd, err := requiredChild(stbl, "stsd")
	if err != nil {
		return TrackInfo{}, err
	}
	codec, coded, err := parseStsd(stsd)
	if err != nil {
		return TrackInfo{}, err
	}

	return TrackInfo{
		ID:                trackID,
		Handler:           handler,
		Timescale:         timescale,
		DisplayResolution: display,
		CodedResolution:   coded,
		Codec:             codec,
	}, nil
}

func parseTkhd(tkhd box) (uint32, Resolution, error) {
	payload := tkhd.payload()
	if len(payload) < 4 {
		return 0, Resolution{}, fmt.Errorf("tkhd at offset %d is too short", tkhd.start)
	}
	version := payload[0]

	var trackOffset, sizeOffset int
	switch version {
	case 0:
		trackOffset, sizeOffset = 12, 76
	case 1:
		trackOffset, sizeOffset = 20, 88
	default:
		return 0, Resolution{}, fmt.Errorf("tkhd at offset %d has unsupported version %d", tkhd.start, version)
	}
	if len(payload) < sizeOffset+8 {
		return 0, Resolution{}, fmt.Errorf("tkhd at offset %d is too short for version %d", tkhd.start, version)
	}

	trackID := binary.BigEndian.Uint32(payload[trackOffset : trackOffset+4])
	width := binary.BigEndian.Uint32(payload[sizeOffset : sizeOffset+4])
	height := binary.BigEndian.Uint32(payload[sizeOffset+4 : sizeOffset+8])
	return trackID, Resolution{Width: width >> 16, Height: height >> 16}, nil
}

func parseHdlr(hdlr box) (string, error) {
	payload := hdlr.payload()
	if len(payload) < 12 {
		return "", fmt.Errorf("hdlr at offset %d is too short", hdlr.start)
	}
	return string(payload[8:12]), nil
}

func parseMdhd(mdhd box) (uint32, error) {
	payload := mdhd.payload()
	if len(payload) < 4 {
		return 0, fmt.Errorf("mdhd at offset %d is too short", mdhd.start)
	}
	offset := 12
	switch payload[0] {
	case 0:
	case 1:
		offset = 20
	default:
		return 0, fmt.Errorf("mdhd at offset %d has unsupported version %d", mdhd.start, payload[0])
	}
	if len(payload) < offset+4 {
		return 0, fmt.Errorf("mdhd at offset %d is too short", mdhd.start)
	}
	timescale := binary.BigEndian.Uint32(payload[offset : offset+4])
	if timescale == 0 {
		return 0, fmt.Errorf("mdhd at offset %d has zero timescale", mdhd.start)
	}
	return timescale, nil
}
