package bdav

import (
	"encoding/binary"
	"fmt"
	"os"
)

// PlayItem is a section of a playlist timeline backed by one clip.
type PlayItem struct {
	Index               int       `json:"index"`
	ClipID              string    `json:"clipId"`
	CodecID             string    `json:"codecId"`
	STCID               uint8     `json:"stcId"`
	InTime              MediaTime `json:"inTime"`
	OutTime             MediaTime `json:"outTime"`
	ConnectionCondition uint8     `json:"connectionCondition"`
	MultiAngle          bool      `json:"multiAngle"`
}

// Playlist is a parsed MPLS/RPLS playlist.
type Playlist struct {
	Version   string     `json:"version"`
	ListAddr  uint32     `json:"listAddress"`
	MarkAddr  uint32     `json:"markAddress"`
	ExtAddr   uint32     `json:"extensionAddress"`
	PlayItems []PlayItem `json:"playItems"`
	Marks     []ClipMark `json:"marks"`
}

// ParseMPLS parses an MPLS/BDAV RPLS playlist in memory.
func ParseMPLS(data []byte) (*Playlist, error) {
	if len(data) < 40 {
		return nil, fmt.Errorf("%w: file is too short (%d bytes)", ErrNotMPLS, len(data))
	}
	if string(data[:4]) != "MPLS" {
		return nil, ErrNotMPLS
	}
	p := &Playlist{Version: ascii(data, 4, 4)}
	p.ListAddr = binary.BigEndian.Uint32(data[8:12])
	p.MarkAddr = binary.BigEndian.Uint32(data[12:16])
	p.ExtAddr = binary.BigEndian.Uint32(data[16:20])
	if err := p.parsePlayItems(data); err != nil {
		return nil, err
	}
	if err := p.parseMarks(data); err != nil {
		return nil, err
	}
	return p, nil
}

// OpenMPLS reads and parses an MPLS/RPLS playlist.
func OpenMPLS(path string) (*Playlist, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseMPLS(data)
}

func (p *Playlist) parsePlayItems(data []byte) error {
	if p.ListAddr == 0 {
		return nil
	}
	body, err := boundedSection(data, int(p.ListAddr), 6)
	if err != nil {
		return fmt.Errorf("bdav: playlist PlayList: %w", err)
	}
	count := int(binary.BigEndian.Uint16(body[2:4]))
	pos := 6
	for i := 0; i < count; i++ {
		if pos+2 > len(body) {
			return fmt.Errorf("bdav: playitem %d is truncated", i)
		}
		n := int(binary.BigEndian.Uint16(body[pos : pos+2]))
		start := pos + 2
		end := start + n
		if n < 20 || end > len(body) {
			return fmt.Errorf("bdav: playitem %d has invalid length %d", i, n)
		}
		pi := PlayItem{
			Index: i, ClipID: ascii(body, start, 5), CodecID: ascii(body, start+5, 4),
		}
		flags := binary.BigEndian.Uint16(body[start+9 : start+11])
		pi.MultiAngle = flags&0x0010 != 0
		pi.ConnectionCondition = uint8(flags & 0x0f)
		pi.STCID = body[start+11]
		pi.InTime = MediaTime(binary.BigEndian.Uint32(body[start+12 : start+16]))
		pi.OutTime = MediaTime(binary.BigEndian.Uint32(body[start+16 : start+20]))
		if pi.OutTime < pi.InTime {
			return fmt.Errorf("bdav: playitem %d out_time %s precedes in_time %s", i, pi.OutTime, pi.InTime)
		}
		p.PlayItems = append(p.PlayItems, pi)
		pos = end
	}
	return nil
}

func (p *Playlist) parseMarks(data []byte) error {
	if p.MarkAddr == 0 {
		return nil
	}
	body, err := boundedSection(data, int(p.MarkAddr), 2)
	if err != nil {
		return fmt.Errorf("bdav: playlist PlayListMark: %w", err)
	}
	count := int(binary.BigEndian.Uint16(body[:2]))
	if 2+count*14 > len(body) {
		return fmt.Errorf("bdav: playlist mark count %d exceeds section", count)
	}
	pos := 2
	for i := 0; i < count; i++ {
		m := ClipMark{
			Index: i, Type: body[pos+1],
			PlayItemRef: binary.BigEndian.Uint16(body[pos+2 : pos+4]),
			Time:        MediaTime(binary.BigEndian.Uint32(body[pos+4 : pos+8])),
			EntryESPID:  binary.BigEndian.Uint16(body[pos+8 : pos+10]),
			Duration:    MediaTime(binary.BigEndian.Uint32(body[pos+10 : pos+14])),
		}
		p.Marks = append(p.Marks, m)
		pos += 14
	}
	return nil
}

// Chapters returns entry marks (chapter type 1) in playlist order.
func (p *Playlist) Chapters() []ClipMark {
	out := make([]ClipMark, 0)
	for _, m := range p.Marks {
		if m.Type == 1 {
			out = append(out, m)
		}
	}
	return out
}

// PlayItem returns a playitem by reference.
func (p *Playlist) PlayItem(ref uint16) (*PlayItem, error) {
	if int(ref) >= len(p.PlayItems) {
		return nil, fmt.Errorf("bdav: playlist mark references playitem %d (have %d)", ref, len(p.PlayItems))
	}
	return &p.PlayItems[ref], nil
}
