package bdav

import (
	"encoding/binary"
	"fmt"
	"os"
)

// ClipInfo is the subset of CLPI ClipInfo relevant to source-packet indexing.
type ClipInfo struct {
	StreamType       byte   `json:"streamType"`
	ApplicationType  byte   `json:"applicationType"`
	IsATCDelta       bool   `json:"isAtcDelta"`
	TSRecordingRate  uint32 `json:"tsRecordingRate"`
	NumSourcePackets uint32 `json:"numSourcePackets"`
}

// STCSequence identifies one STC timeline inside an ATC sequence.
type STCSequence struct {
	PCRPID                uint16    `json:"pcrPid"`
	SPNSTCStart           uint32    `json:"spnStcStart"`
	PresentationStartTime MediaTime `json:"presentationStartTime"`
	PresentationEndTime   MediaTime `json:"presentationEndTime"`
}

// ATCSequence groups STC timelines.
type ATCSequence struct {
	SPNATCStart uint32        `json:"spnAtcStart"`
	OffsetSTCID uint8         `json:"offsetStcId"`
	STC         []STCSequence `json:"stc"`
}

// ProgramStream is one elementary stream declared by the clip.
type ProgramStream struct {
	PID        uint16 `json:"pid"`
	CodingType byte   `json:"codingType"`
	Format     byte   `json:"format"`
	Rate       byte   `json:"rate"`
	Aspect     byte   `json:"aspect"`
	Language   string `json:"language,omitempty"`
}

// Program is one program-map entry in the clip.
type Program struct {
	SPNProgramSequenceStart uint32          `json:"spnProgramSequenceStart"`
	ProgramMapPID           uint16          `json:"programMapPid"`
	Streams                 []ProgramStream `json:"streams"`
}

// EPCoarse is an EP_map coarse entry.
type EPCoarse struct {
	RefFineID int    `json:"refFineId"`
	PTS       uint32 `json:"pts"`
	SPN       uint32 `json:"spn"`
}

// EPFine is an EP_map fine entry.
type EPFine struct {
	AngleChange        bool   `json:"angleChange"`
	IEndPositionOffset uint8  `json:"iEndPositionOffset"`
	PTS                uint32 `json:"pts"`
	SPN                uint16 `json:"spn"`
}

// EPEntry is a decoded access point combining one coarse and one fine entry.
type EPEntry struct {
	Index              int       `json:"index"`
	FineIndex          int       `json:"fineIndex"`
	CoarseIndex        int       `json:"coarseIndex"`
	PTS                MediaTime `json:"pts"`
	SPN                uint32    `json:"spn"`
	AngleChange        bool      `json:"angleChange"`
	IEndPositionOffset uint8     `json:"iEndPositionOffset"`
}

// EPStream is one EP_map_for_one_stream_PID entry.
type EPStream struct {
	PID        uint16     `json:"pid"`
	StreamType byte       `json:"streamType"`
	Coarse     []EPCoarse `json:"coarse"`
	Fine       []EPFine   `json:"fine"`
	Entries    []EPEntry  `json:"entries"`
}

// ClipMark is a mark stored in the CLPI ClipMark section. Playlist marks use
// the same time domain and field layout.
type ClipMark struct {
	Index       int       `json:"index"`
	Type        byte      `json:"type"`
	PlayItemRef uint16    `json:"playItemRef"`
	Time        MediaTime `json:"time"`
	EntryESPID  uint16    `json:"entryEsPid"`
	Duration    MediaTime `json:"duration"`
}

// CLPI is a parsed Clip Information file.
type CLPI struct {
	Version          string        `json:"version"`
	SequenceInfoAddr uint32        `json:"sequenceInfoAddress"`
	ProgramInfoAddr  uint32        `json:"programInfoAddress"`
	CPIAddr          uint32        `json:"cpiAddress"`
	ClipMarkAddr     uint32        `json:"clipMarkAddress"`
	ExtDataAddr      uint32        `json:"extensionDataAddress"`
	Clip             ClipInfo      `json:"clip"`
	Sequences        []ATCSequence `json:"sequences"`
	Programs         []Program     `json:"programs"`
	EPStreams        []EPStream    `json:"epStreams"`
	Marks            []ClipMark    `json:"marks"`
	CPIType          byte          `json:"cpiType"`
}

// ParseCLPI parses a CLPI file held in memory.
func ParseCLPI(data []byte) (*CLPI, error) {
	if len(data) < 40 {
		return nil, fmt.Errorf("%w: file is too short (%d bytes)", ErrNotCLPI, len(data))
	}
	if string(data[:4]) != "CLPI" {
		return nil, ErrNotCLPI
	}
	c := &CLPI{Version: ascii(data, 4, 4)}
	c.SequenceInfoAddr = binary.BigEndian.Uint32(data[8:12])
	c.ProgramInfoAddr = binary.BigEndian.Uint32(data[12:16])
	c.CPIAddr = binary.BigEndian.Uint32(data[16:20])
	c.ClipMarkAddr = binary.BigEndian.Uint32(data[20:24])
	c.ExtDataAddr = binary.BigEndian.Uint32(data[24:28])

	if err := c.parseClipInfo(data); err != nil {
		return nil, err
	}
	if err := c.parseSequenceInfo(data); err != nil {
		return nil, err
	}
	if err := c.parseProgramInfo(data); err != nil {
		return nil, err
	}
	if err := c.parseCPI(data); err != nil {
		return nil, err
	}
	if err := c.parseClipMarks(data); err != nil {
		return nil, err
	}
	return c, nil
}

// OpenCLPI reads and parses a CLPI file.
func OpenCLPI(path string) (*CLPI, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseCLPI(data)
}

// Chapters returns type-1 clip marks in file order.
func (c *CLPI) Chapters() []ClipMark {
	out := make([]ClipMark, 0)
	for _, m := range c.Marks {
		if m.Type == 1 {
			out = append(out, m)
		}
	}
	return out
}

func (c *CLPI) parseClipInfo(data []byte) error {
	body, err := boundedSection(data, 40, 20)
	if err != nil {
		return fmt.Errorf("bdav: CLPI ClipInfo: %w", err)
	}
	c.Clip.StreamType = body[2]
	c.Clip.ApplicationType = body[3]
	c.Clip.IsATCDelta = body[7]&1 != 0
	c.Clip.TSRecordingRate = binary.BigEndian.Uint32(body[8:12])
	c.Clip.NumSourcePackets = binary.BigEndian.Uint32(body[12:16])
	return nil
}

func (c *CLPI) parseSequenceInfo(data []byte) error {
	if c.SequenceInfoAddr == 0 {
		return nil
	}
	body, err := boundedSection(data, int(c.SequenceInfoAddr), 6)
	if err != nil {
		return fmt.Errorf("bdav: CLPI SequenceInfo: %w", err)
	}
	count := int(body[5])
	br := newBitReader(body)
	if err := br.seekByte(6); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		atc := ATCSequence{}
		v, err := br.readBE32()
		if err != nil {
			return err
		}
		atc.SPNATCStart = v
		v8, err := br.read(8)
		if err != nil {
			return err
		}
		numSTC := int(v8)
		v8, err = br.read(8)
		if err != nil {
			return err
		}
		atc.OffsetSTCID = uint8(v8)
		for j := 0; j < numSTC; j++ {
			stc := STCSequence{}
			v16, err := br.readBE16()
			if err != nil {
				return err
			}
			stc.PCRPID = v16
			if stc.SPNSTCStart, err = br.readBE32(); err != nil {
				return err
			}
			if v, err = br.readBE32(); err != nil {
				return err
			}
			stc.PresentationStartTime = MediaTime(v)
			if v, err = br.readBE32(); err != nil {
				return err
			}
			stc.PresentationEndTime = MediaTime(v)
			atc.STC = append(atc.STC, stc)
		}
		c.Sequences = append(c.Sequences, atc)
	}
	return nil
}

func (c *CLPI) parseProgramInfo(data []byte) error {
	if c.ProgramInfoAddr == 0 {
		return nil
	}
	body, err := boundedSection(data, int(c.ProgramInfoAddr), 6)
	if err != nil {
		return fmt.Errorf("bdav: CLPI ProgramInfo: %w", err)
	}
	count := int(body[5])
	br := newBitReader(body)
	if err := br.seekByte(6); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		p := Program{}
		if p.SPNProgramSequenceStart, err = br.readBE32(); err != nil {
			return err
		}
		if p.ProgramMapPID, err = br.readBE16(); err != nil {
			return err
		}
		v, err := br.read(8)
		if err != nil {
			return err
		}
		numStreams := int(v)
		if _, err = br.read(8); err != nil {
			return err
		}
		for j := 0; j < numStreams; j++ {
			ps := ProgramStream{}
			if ps.PID, err = br.readBE16(); err != nil {
				return err
			}
			v, err = br.read(8)
			if err != nil {
				return err
			}
			attrLen := int(v)
			attrStart := br.bytePos()
			if err = br.skip(8); err != nil {
				return err
			}
			if v, err = br.read(8); err != nil {
				return err
			}
			ps.CodingType = byte(v)
			switch ps.CodingType {
			case 0x01, 0x02, 0xea, 0x1b, 0x20, 0x24:
				if v, err = br.read(4); err != nil {
					return err
				}
				ps.Format = byte(v)
				if v, err = br.read(4); err != nil {
					return err
				}
				ps.Rate = byte(v)
				if v, err = br.read(4); err != nil {
					return err
				}
				ps.Aspect = byte(v)
			case 0x03, 0x04, 0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0xa1, 0xa2:
				if v, err = br.read(4); err != nil {
					return err
				}
				ps.Format = byte(v)
				if v, err = br.read(4); err != nil {
					return err
				}
				ps.Rate = byte(v)
				lang := make([]byte, 3)
				for k := range lang {
					if v, err = br.read(8); err != nil {
						return err
					}
					lang[k] = byte(v)
				}
				ps.Language = string(lang)
			}
			if err = br.seekByte(attrStart + attrLen); err != nil {
				return err
			}
			p.Streams = append(p.Streams, ps)
		}
		c.Programs = append(c.Programs, p)
	}
	return nil
}

func (c *CLPI) parseClipMarks(data []byte) error {
	if c.ClipMarkAddr == 0 {
		return nil
	}
	body, err := boundedSection(data, int(c.ClipMarkAddr), 4)
	if err != nil {
		return fmt.Errorf("bdav: CLPI ClipMark: %w", err)
	}
	count, _ := u16(body, 2)
	if int(count)*14 > len(body)-4 {
		return fmt.Errorf("bdav: CLPI ClipMark count %d exceeds section", count)
	}
	off := 4
	for i := 0; i < int(count); i++ {
		m := ClipMark{Index: i, Type: body[off+1]}
		m.PlayItemRef = binary.BigEndian.Uint16(body[off+2 : off+4])
		m.Time = MediaTime(binary.BigEndian.Uint32(body[off+4 : off+8]))
		m.EntryESPID = binary.BigEndian.Uint16(body[off+8 : off+10])
		m.Duration = MediaTime(binary.BigEndian.Uint32(body[off+10 : off+14]))
		c.Marks = append(c.Marks, m)
		off += 14
	}
	return nil
}
