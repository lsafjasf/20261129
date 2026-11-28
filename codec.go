package cmafswitch

import (
	"encoding/binary"
	"fmt"
	"strings"
)

func parseStsd(stsd box) (CodecInfo, Resolution, error) {
	payload := stsd.payload()
	if len(payload) < 8 {
		return CodecInfo{}, Resolution{}, fmt.Errorf("stsd at offset %d is too short", stsd.start)
	}
	entryCount := binary.BigEndian.Uint32(payload[4:8])
	if entryCount == 0 {
		return CodecInfo{}, Resolution{}, fmt.Errorf("stsd at offset %d has no sample entries", stsd.start)
	}

	entry, err := readBoxAt(stsd.data, stsd.payloadStart+8)
	if err != nil {
		return CodecInfo{}, Resolution{}, fmt.Errorf("parse stsd entry: %w", err)
	}
	if entry.end > stsd.end {
		return CodecInfo{}, Resolution{}, fmt.Errorf("stsd sample entry overruns stsd")
	}
	if len(entry.payload()) < 78 {
		return CodecInfo{}, Resolution{}, fmt.Errorf("video sample entry %q at offset %d is too short", entry.typ, entry.start)
	}

	entryPayload := entry.payload()
	coded := Resolution{
		Width:  uint32(binary.BigEndian.Uint16(entryPayload[24:26])),
		Height: uint32(binary.BigEndian.Uint16(entryPayload[26:28])),
	}

	format := entry.typ
	if entry.typ == "encv" {
		original, err := originalFormat(entry)
		if err != nil {
			return CodecInfo{}, Resolution{}, err
		}
		format = original
	}

	children, err := childBoxes(entry, 78)
	if err != nil {
		return CodecInfo{}, Resolution{}, err
	}
	config, configType := codecConfig(format, children)
	codec, err := parseCodecConfig(format, configType, config)
	if err != nil {
		return CodecInfo{}, Resolution{}, err
	}
	codec.SampleEntry = entry.typ
	return codec, coded, nil
}

func childBoxes(parent box, skip int) ([]box, error) {
	var out []box
	start := parent.payloadStart + skip
	for off := start; off < parent.end; {
		child, err := readBoxAt(parent.data, off)
		if err != nil {
			return nil, fmt.Errorf("in %q box at offset %d: %w", parent.typ, parent.start, err)
		}
		if child.end > parent.end {
			return nil, fmt.Errorf("child %q at offset %d overruns %q", child.typ, child.start, parent.typ)
		}
		out = append(out, child)
		off = child.end
	}
	return out, nil
}

func originalFormat(entry box) (string, error) {
	children, err := childBoxes(entry, 78)
	if err != nil {
		return "", err
	}
	for _, child := range children {
		if child.typ != "sinf" {
			continue
		}
		frma, ok, err := firstChild(child, "frma")
		if err != nil {
			return "", err
		}
		if !ok || len(frma.payload()) < 4 {
			return "", fmt.Errorf("encv entry at offset %d has no usable frma box", entry.start)
		}
		return string(frma.payload()[:4]), nil
	}
	return "", fmt.Errorf("encv entry at offset %d has no sinf/frma box", entry.start)
}

func codecConfig(format string, children []box) (box, string) {
	var want string
	switch format {
	case "avc1", "avc3":
		want = "avcC"
	case "hvc1", "hev1":
		want = "hvcC"
	case "vp09":
		want = "vpcC"
	case "av01":
		want = "av1C"
	default:
		return box{}, ""
	}
	for _, child := range children {
		if child.typ == want {
			return child, want
		}
	}
	return box{}, want
}

func parseCodecConfig(format, configType string, config box) (CodecInfo, error) {
	codec := CodecInfo{Family: format}
	if configType == "" {
		codec.String = format
		return codec, nil
	}
	if config.typ == "" {
		return CodecInfo{}, fmt.Errorf("sample entry %q is missing codec configuration box %q", format, configType)
	}

	payload := config.payload()
	codec.ConfigHash = hashHex(payload)
	switch configType {
	case "avcC":
		return parseAVCC(format, payload, codec)
	case "hvcC":
		return parseHVCC(format, payload, codec)
	case "vpcC":
		return parseVPCC(format, payload, codec)
	case "av1C":
		return parseAV1C(format, payload, codec)
	default:
		return CodecInfo{}, fmt.Errorf("unsupported codec configuration %q", configType)
	}
}

func parseAVCC(format string, payload []byte, codec CodecInfo) (CodecInfo, error) {
	if len(payload) < 4 {
		return CodecInfo{}, fmt.Errorf("%s box is too short", format)
	}
	profile := int(payload[1])
	level := int(payload[3])
	codec.ProfileIDC = profile
	codec.LevelIDC = level
	codec.Profile = avcProfileName(profile)
	codec.String = fmt.Sprintf("%s.%02X%02X%02X", format, payload[1], payload[2], payload[3])
	return codec, nil
}

func parseHVCC(format string, payload []byte, codec CodecInfo) (CodecInfo, error) {
	if len(payload) < 13 {
		return CodecInfo{}, fmt.Errorf("%s box is too short", format)
	}
	profileByte := payload[1]
	space := int(profileByte >> 6)
	tier := (profileByte >> 5) & 1
	profile := int(profileByte & 0x1f)
	level := int(payload[12])
	codec.ProfileIDC = profile
	codec.LevelIDC = level
	codec.Profile = hevcProfileName(profile)

	spaceName := []string{"", "A", "B", "C"}[space]
	tierName := "L"
	if tier == 1 {
		tierName = "H"
	}
	codec.String = fmt.Sprintf("%s.%s%d.%X.%s%d", format, spaceName, profile,
		binary.BigEndian.Uint32(payload[2:6]), tierName, level)
	constraints := strings.TrimRight(fmt.Sprintf("%02X%02X%02X%02X%02X%02X",
		payload[6], payload[7], payload[8], payload[9], payload[10], payload[11]), "0")
	if constraints != "" {
		codec.String += "." + constraints
	}
	return codec, nil
}

func parseVPCC(format string, payload []byte, codec CodecInfo) (CodecInfo, error) {
	if len(payload) < 7 {
		return CodecInfo{}, fmt.Errorf("%s box is too short", format)
	}
	profile := int(payload[4])
	level := int(payload[5])
	bitDepth := int(payload[6] >> 4)
	codec.ProfileIDC = profile
	codec.LevelIDC = level
	codec.Profile = fmt.Sprintf("Profile %d", profile)
	codec.String = fmt.Sprintf("%s.%02d.%02d.%02d", format, profile, level, bitDepth)
	return codec, nil
}

func parseAV1C(format string, payload []byte, codec CodecInfo) (CodecInfo, error) {
	if len(payload) < 3 {
		return CodecInfo{}, fmt.Errorf("%s box is too short", format)
	}
	profile := int(payload[1] >> 5)
	level := int(payload[1] & 0x1f)
	codec.ProfileIDC = profile
	codec.LevelIDC = level
	codec.Profile = av1ProfileName(profile)
	codec.String = fmt.Sprintf("%s.%d.%d", format, profile, level)
	return codec, nil
}

func avcProfileName(profile int) string {
	switch profile {
	case 66:
		return "Baseline"
	case 77:
		return "Main"
	case 88:
		return "Extended"
	case 100:
		return "High"
	case 110:
		return "High 10"
	case 122:
		return "High 4:2:2"
	case 144:
		return "High 4:4:4"
	case 244:
		return "High 4:4:4 Predictive"
	default:
		return fmt.Sprintf("Profile %d", profile)
	}
}

func hevcProfileName(profile int) string {
	switch profile {
	case 1:
		return "Main"
	case 2:
		return "Main 10"
	case 3:
		return "Main Still Picture"
	case 4:
		return "Range Extensions"
	default:
		return fmt.Sprintf("Profile %d", profile)
	}
}

func av1ProfileName(profile int) string {
	switch profile {
	case 0:
		return "Main"
	case 1:
		return "High"
	case 2:
		return "Professional"
	default:
		return fmt.Sprintf("Profile %d", profile)
	}
}
