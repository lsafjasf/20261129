package mpls

import (
	"encoding/binary"
	"fmt"
)

type reader struct {
	buf []byte
	pos int
}

func (r *reader) u8() (byte, error) {
	if r.pos+1 > len(r.buf) {
		return 0, fmt.Errorf("mpls: unexpected end at offset %d", r.pos)
	}
	v := r.buf[r.pos]
	r.pos++
	return v, nil
}

func (r *reader) u16() (uint16, error) {
	if r.pos+2 > len(r.buf) {
		return 0, fmt.Errorf("mpls: unexpected end at offset %d", r.pos)
	}
	v := binary.BigEndian.Uint16(r.buf[r.pos:])
	r.pos += 2
	return v, nil
}

func (r *reader) u32() (uint32, error) {
	if r.pos+4 > len(r.buf) {
		return 0, fmt.Errorf("mpls: unexpected end at offset %d", r.pos)
	}
	v := binary.BigEndian.Uint32(r.buf[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *reader) bytes(n int) ([]byte, error) {
	if r.pos+n > len(r.buf) {
		return nil, fmt.Errorf("mpls: unexpected end at offset %d", r.pos)
	}
	v := r.buf[r.pos : r.pos+n]
	r.pos += n
	return v, nil
}

func (r *reader) skip(n int) error {
	_, err := r.bytes(n)
	return err
}

// Parse decodes an .mpls playlist, focusing on PlayItems and STN_tables.
func Parse(data []byte) (*Playlist, error) {
	r := &reader{buf: data}
	magic, err := r.bytes(4)
	if err != nil || string(magic) != "MPLS" {
		return nil, fmt.Errorf("mpls: bad magic %q", magic)
	}
	ver, err := r.bytes(4)
	if err != nil {
		return nil, err
	}
	pl := &Playlist{Version: string(ver)}

	playlistAddr, err := r.u32()
	if err != nil {
		return nil, err
	}
	if int(playlistAddr) >= len(data) {
		return nil, fmt.Errorf("mpls: playlist address %d out of range", playlistAddr)
	}

	pr := &reader{buf: data, pos: int(playlistAddr)}
	if _, err := pr.u32(); err != nil { // PlayList length
		return nil, err
	}
	if err := pr.skip(2); err != nil { // reserved
		return nil, err
	}
	numItems, err := pr.u16()
	if err != nil {
		return nil, err
	}
	numSubPaths, err := pr.u16()
	if err != nil {
		return nil, err
	}

	for i := 0; i < int(numItems); i++ {
		item, err := parsePlayItem(pr)
		if err != nil {
			return nil, fmt.Errorf("mpls: playitem %d: %w", i, err)
		}
		pl.PlayItems = append(pl.PlayItems, *item)
	}
	// SubPaths are skipped: menu streams for the main path come from
	// PlayItems. SubPath parsing can be added if pip entries need it.
	_ = numSubPaths
	return pl, nil
}

func parsePlayItem(r *reader) (*PlayItem, error) {
	start := r.pos
	length, err := r.u16()
	if err != nil {
		return nil, err
	}
	name, err := r.bytes(5)
	if err != nil {
		return nil, err
	}
	item := &PlayItem{ClipFile: string(name)}
	if err := r.skip(4); err != nil { // codec id "M2TS"
		return nil, err
	}
	flags, err := r.u16() // reserved(11) + is_multi_angle(1) + connection_condition(4)
	if err != nil {
		return nil, err
	}
	multiAngle := flags&0x0010 != 0
	if item.STCId, err = r.u8(); err != nil {
		return nil, err
	}
	if err := r.skip(8); err != nil { // IN_time + OUT_time
		return nil, err
	}
	if err := r.skip(8); err != nil { // UO_mask_table
		return nil, err
	}
	if err := r.skip(1); err != nil { // random_access_flag + reserved
		return nil, err
	}
	stillMode, err := r.u8()
	if err != nil {
		return nil, err
	}
	if stillMode == 0x01 {
		if err := r.skip(2); err != nil { // Still_time
			return nil, err
		}
	}
	if multiAngle {
		angles, err := r.u8()
		if err != nil {
			return nil, err
		}
		if angles > 1 {
			// Each extra angle: clip name(5) + codec id(4) + STC id(1).
			if err := r.skip(int(angles-1) * 10); err != nil {
				return nil, err
			}
		}
	}
	stn, err := parseSTNTable(r)
	if err != nil {
		return nil, err
	}
	item.STN = *stn
	r.pos = start + 2 + int(length) // tolerate unknown trailing fields
	return item, nil
}
