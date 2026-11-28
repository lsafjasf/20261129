// Package scte35 parses binary SCTE-35 splice_info_section payloads.
package scte35

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// TicksPerSecond is the SCTE-35 MPEG clock rate.
	TicksPerSecond = int64(90_000)
	// PTSPeriod is the number of distinct values in a 33-bit PTS.
	PTSPeriod = uint64(1) << 33
)

// SpliceTime is the optional splice_time() field carried by splice_insert and
// time_signal commands. PTS is the raw 33-bit splice_time value.
type SpliceTime struct {
	Specified bool
	PTS       uint64
}

// BreakDuration is the duration carried by a splice_insert command.
type BreakDuration struct {
	AutoReturn bool
	Ticks      uint64
}

// Descriptor is a parsed splice descriptor. ID is populated for segmentation
// descriptors, while Data is the unparsed descriptor payload.
type Descriptor struct {
	Tag  byte
	Data []byte

	SegmentationEventID   *uint32
	SegmentationTypeID    *byte
	SegmentationDuration  *uint64
	SegmentationUPIDType  *byte
	SegmentationUPID      []byte
	SegmentationCanceled  bool
	SegmentationProgram   *bool
	SegmentationSubNumber *byte
}

// Cue is a decoded splice_info_section.
type Cue struct {
	TableID          byte
	SectionLength    int
	ProtocolVersion  byte
	Encrypted        bool
	EncryptionAlgo   byte
	PTSAdjustment    uint64
	CWIndex          byte
	Tier             uint16
	SpliceCommandLen int
	SpliceCommand    byte

	SpliceEventID    *uint32
	OutOfNetwork     bool
	ProgramSplice    bool
	DurationFlag     bool
	SpliceImmediate  bool
	UniqueProgramID  *uint16
	AvailNum         *byte
	AvailsExpected   *byte
	SpliceTime       *SpliceTime
	BreakDuration    *BreakDuration
	Descriptors      []Descriptor
	SegmentationID   *uint32
	SegmentationType *byte
	CRC32            uint32
}

// AdjustedPTS returns the 33-bit splice PTS after applying pts_adjustment.
func (c *Cue) AdjustedPTS() (uint64, bool) {
	if c == nil || c.SpliceTime == nil || !c.SpliceTime.Specified {
		return 0, false
	}
	return (c.SpliceTime.PTS + c.PTSAdjustment) % PTSPeriod, true
}

// AdjustedPTSSeconds returns the adjusted splice PTS in seconds.
func (c *Cue) AdjustedPTSSeconds() (float64, bool) {
	pts, ok := c.AdjustedPTS()
	if !ok {
		return 0, false
	}
	return float64(pts) / float64(TicksPerSecond), true
}

// DurationSeconds returns the ad duration in seconds. splice_insert
// break_duration takes precedence; a segmentation_duration descriptor is used
// as a fallback for time_signal cues.
func (c *Cue) DurationSeconds() (float64, bool) {
	if c == nil {
		return 0, false
	}
	if c.BreakDuration != nil {
		return float64(c.BreakDuration.Ticks) / float64(TicksPerSecond), true
	}
	for i := range c.Descriptors {
		if c.Descriptors[i].SegmentationDuration != nil {
			return float64(*c.Descriptors[i].SegmentationDuration) / float64(TicksPerSecond), true
		}
	}
	return 0, false
}

// AdID returns the identifier used to suppress repeated ad cut-ins. The splice
// event ID is authoritative; segmentation_event_id is the fallback.
func (c *Cue) AdID() (uint32, bool) {
	if c == nil {
		return 0, false
	}
	if c.SpliceEventID != nil {
		return *c.SpliceEventID, true
	}
	if c.SegmentationID != nil {
		return *c.SegmentationID, true
	}
	return 0, false
}

// Parse decodes a complete splice_info_section.
func Parse(data []byte) (*Cue, error) {
	if len(data) < 3 {
		return nil, errors.New("SCTE-35 section is too short")
	}
	if data[0] != 0xFC {
		return nil, fmt.Errorf("unexpected SCTE-35 table_id 0x%02x", data[0])
	}

	br := newBitReader(data)
	tableID, _ := br.readByte()
	if _, err := br.readBits(1); err != nil { // section_syntax_indicator
		return nil, err
	}
	if _, err := br.readBits(1); err != nil { // private_indicator
		return nil, err
	}
	if _, err := br.readBits(2); err != nil { // sap_type
		return nil, err
	}
	sectionLengthValue, err := br.readBits(12)
	if err != nil {
		return nil, err
	}
	sectionLength := int(sectionLengthValue)
	sectionEnd := 3 + sectionLength
	if sectionLength < 4 {
		return nil, fmt.Errorf("invalid SCTE-35 section_length %d", sectionLength)
	}
	if len(data) < sectionEnd {
		return nil, fmt.Errorf("truncated SCTE-35 section: have %d bytes, need %d", len(data), sectionEnd)
	}
	section := data[:sectionEnd]

	cue := &Cue{TableID: tableID, SectionLength: sectionLength}
	if cue.ProtocolVersion, err = br.readByte(); err != nil {
		return nil, err
	}
	encrypted, err := br.readBits(1)
	if err != nil {
		return nil, err
	}
	cue.Encrypted = encrypted == 1
	encryptionAlgo, err := br.readBits(6)
	if err != nil {
		return nil, err
	}
	cue.EncryptionAlgo = byte(encryptionAlgo)
	if cue.PTSAdjustment, err = br.readBits(33); err != nil {
		return nil, err
	}
	if cue.CWIndex, err = br.readByte(); err != nil {
		return nil, err
	}
	tier, err := br.readBits(12)
	if err != nil {
		return nil, err
	}
	cue.Tier = uint16(tier)
	commandLength, err := br.readBits(12)
	if err != nil {
		return nil, err
	}
	cue.SpliceCommandLen = int(commandLength)
	if cue.SpliceCommand, err = br.readByte(); err != nil {
		return nil, err
	}

	if cue.Encrypted {
		return nil, errors.New("encrypted SCTE-35 sections are not supported")
	}

	commandData, err := br.readBytes(cue.SpliceCommandLen)
	if err != nil {
		return nil, fmt.Errorf("parse splice_command: %w", err)
	}
	if err := parseCommand(cue, commandData); err != nil {
		return nil, err
	}

	descriptorLoopLengthValue, err := br.readBits(16)
	if err != nil {
		return nil, fmt.Errorf("parse descriptor_loop_length: %w", err)
	}
	descriptorLoopLength := int(descriptorLoopLengthValue)
	descriptorData, err := br.readBytes(descriptorLoopLength)
	if err != nil {
		return nil, fmt.Errorf("parse descriptors: %w", err)
	}
	if cue.Descriptors, err = parseDescriptors(descriptorData); err != nil {
		return nil, err
	}
	for i := range cue.Descriptors {
		d := &cue.Descriptors[i]
		if d.SegmentationEventID != nil && cue.SegmentationID == nil {
			cue.SegmentationID = d.SegmentationEventID
		}
		if d.SegmentationTypeID != nil && cue.SegmentationType == nil {
			cue.SegmentationType = d.SegmentationTypeID
		}
	}

	crcOffset := sectionEnd - 4
	if crcOffset < 0 || crcOffset+4 > len(section) {
		return nil, errors.New("SCTE-35 section has no CRC")
	}
	cue.CRC32 = uint32(section[crcOffset])<<24 |
		uint32(section[crcOffset+1])<<16 |
		uint32(section[crcOffset+2])<<8 |
		uint32(section[crcOffset+3])
	return cue, nil
}

// DecodeCue accepts standard/raw URL-safe base64 or a hexadecimal section. It
// also accepts JSON strings and simple CUE="..." attribute values.
func DecodeCue(value string) (*Cue, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("empty SCTE-35 cue")
	}
	if strings.HasPrefix(value, "\"") {
		var unquoted string
		if err := json.Unmarshal([]byte(value), &unquoted); err == nil {
			value = unquoted
		}
	}
	if key, attr, ok := strings.Cut(value, "="); ok {
		key = strings.ToUpper(strings.TrimSpace(key))
		if key == "CUE" || key == "SCTE35" || key == "SCTE-35" {
			value = strings.Trim(strings.TrimSpace(attr), "\"")
		}
	}

	compact := strings.TrimSpace(value)
	if decoded, err := hex.DecodeString(compact); err == nil && len(decoded) >= 3 && decoded[0] == 0xFC {
		return Parse(decoded)
	}
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if decoded, err := encoding.DecodeString(compact); err == nil {
			return Parse(decoded)
		}
	}
	return nil, fmt.Errorf("invalid SCTE-35 cue encoding %q", compact)
}

func parseCommand(cue *Cue, data []byte) error {
	br := newBitReader(data)
	switch cue.SpliceCommand {
	case 0x05: // splice_insert
		eventID, err := br.readBits(32)
		if err != nil {
			return fmt.Errorf("parse splice_event_id: %w", err)
		}
		id := uint32(eventID)
		cue.SpliceEventID = &id

		canceled, err := br.readBits(1)
		if err != nil {
			return err
		}
		if canceled == 1 {
			if err := br.skip(7); err != nil {
				return err
			}
			return nil
		}
		if err := br.skip(7); err != nil {
			return err
		}
		out, err := br.readBits(1)
		if err != nil {
			return err
		}
		program, err := br.readBits(1)
		if err != nil {
			return err
		}
		durationFlag, err := br.readBits(1)
		if err != nil {
			return err
		}
		immediate, err := br.readBits(1)
		if err != nil {
			return err
		}
		if err := br.skip(4); err != nil {
			return err
		}
		cue.OutOfNetwork = out == 1
		cue.ProgramSplice = program == 1
		cue.DurationFlag = durationFlag == 1
		cue.SpliceImmediate = immediate == 1

		if cue.ProgramSplice && !cue.SpliceImmediate {
			spliceTime, err := parseSpliceTime(br)
			if err != nil {
				return err
			}
			cue.SpliceTime = spliceTime
		}
		if !cue.ProgramSplice {
			componentCount, err := br.readBits(8)
			if err != nil {
				return err
			}
			for range int(componentCount) {
				if _, err := br.readByte(); err != nil {
					return err
				}
				if !cue.SpliceImmediate {
					if _, err := parseSpliceTime(br); err != nil {
						return err
					}
				}
			}
		}
		if cue.DurationFlag {
			autoReturn, err := br.readBits(1)
			if err != nil {
				return err
			}
			if err := br.skip(6); err != nil {
				return err
			}
			duration, err := br.readBits(33)
			if err != nil {
				return err
			}
			cue.BreakDuration = &BreakDuration{AutoReturn: autoReturn == 1, Ticks: duration}
		}
		uniqueProgramID, err := br.readBits(16)
		if err != nil {
			return err
		}
		upid := uint16(uniqueProgramID)
		cue.UniqueProgramID = &upid
		availNum, err := br.readByte()
		if err != nil {
			return err
		}
		availsExpected, err := br.readByte()
		if err != nil {
			return err
		}
		cue.AvailNum = &availNum
		cue.AvailsExpected = &availsExpected
	case 0x06: // time_signal
		spliceTime, err := parseSpliceTime(br)
		if err != nil {
			return err
		}
		cue.SpliceTime = spliceTime
	case 0x07: // bandwidth_reservation
		// No command payload.
	case 0xFC: // private_command
		if _, err := br.readBits(32); err != nil {
			return err
		}
	default:
		// Preserve unknown commands; descriptor parsing can still be useful.
	}
	return nil
}

func parseSpliceTime(br *bitReader) (*SpliceTime, error) {
	specified, err := br.readBits(1)
	if err != nil {
		return nil, err
	}
	if specified == 0 {
		if err := br.skip(7); err != nil {
			return nil, err
		}
		return &SpliceTime{}, nil
	}
	if err := br.skip(6); err != nil {
		return nil, err
	}
	pts, err := br.readBits(33)
	if err != nil {
		return nil, err
	}
	return &SpliceTime{Specified: true, PTS: pts}, nil
}

func (c *Cue) String() string {
	pts, _ := c.AdjustedPTS()
	duration, _ := c.DurationSeconds()
	id, hasID := c.AdID()
	return fmt.Sprintf("command=0x%02x id=%s pts_adjustment=%d adjusted_pts=%d duration=%.3fs",
		c.SpliceCommand, optionalUint32(id, hasID), c.PTSAdjustment, pts, duration)
}

func optionalUint32(value uint32, ok bool) string {
	if !ok {
		return "-"
	}
	return strconv.FormatUint(uint64(value), 10)
}
