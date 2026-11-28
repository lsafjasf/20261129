package testfixture

import (
	"encoding/binary"
	"fmt"
)

const sectorSize = 2048

func Build(spec Spec) ([]byte, error) {
	if len(spec.Titles) == 0 || len(spec.PGCs) == 0 {
		return nil, fmt.Errorf("testfixture: titles and PGCs are required")
	}
	if spec.PTTSector == 0 || spec.PGCITSector == 0 {
		return nil, fmt.Errorf("testfixture: table sectors must be non-zero")
	}
	sectors := spec.PTTSector
	if spec.PGCITSector > sectors {
		sectors = spec.PGCITSector
	}
	data := make([]byte, int(sectors+1)*sectorSize)
	copy(data[:12], "DVDVIDEO-VTS")
	put32(data[0x0C:], spec.VTSLastSector)
	put32(data[0xC4:], spec.TitleVOBSStart)
	put32(data[0xC8:], spec.PTTSector)
	put32(data[0xCC:], spec.PGCITSector)

	ptt := data[int(spec.PTTSector)*sectorSize:]
	if err := buildPTT(ptt, spec.Titles); err != nil {
		return nil, err
	}
	pgcit := data[int(spec.PGCITSector)*sectorSize:]
	if err := buildPGCIT(pgcit, spec.PGCs); err != nil {
		return nil, err
	}
	return data, nil
}

func buildPTT(sector []byte, titles []Title) error {
	const header = 8
	infoStart := header + 4*len(titles)
	infoLen := 0
	for _, title := range titles {
		infoLen += 4 * len(title.Parts)
	}
	if infoStart+infoLen > len(sector) {
		return fmt.Errorf("testfixture: PTT does not fit in one sector")
	}
	put16(sector, uint16(len(titles)))
	last := infoStart + infoLen - 1
	put32(sector[4:], uint32(last))

	cursor := infoStart
	for i, title := range titles {
		put32(sector[header+i*4:], uint32(cursor))
		for _, part := range title.Parts {
			put16(sector[cursor:], part.PGCN)
			put16(sector[cursor+2:], part.PGN)
			cursor += 4
		}
	}
	return nil
}

func buildPGCIT(sector []byte, pgcs []PGC) error {
	const header = 8
	cursor := header + 8*len(pgcs)
	if cursor%2 != 0 {
		cursor++
	}
	for i, pgc := range pgcs {
		start := cursor
		var err error
		cursor, err = buildPGC(sector, start, pgc)
		if err != nil {
			return fmt.Errorf("testfixture: PGC %d: %w", i+1, err)
		}
		ptr := header + i*8
		sector[ptr] = byte(i + 1)
		put32(sector[ptr+4:], uint32(start))
	}
	if cursor > len(sector) {
		return fmt.Errorf("testfixture: PGCIT does not fit in one sector")
	}
	put16(sector, uint16(len(pgcs)))
	put32(sector[4:], uint32(cursor-1))
	return nil
}

func buildPGC(sector []byte, off int, spec PGC) (int, error) {
	if len(spec.Programs) == 0 || len(spec.Cells) == 0 {
		return 0, fmt.Errorf("program and cell tables are required")
	}
	const pgcSize = 236
	pmapOff := pgcSize
	playOff := pmapOff + len(spec.Programs)
	posOff := playOff + 24*len(spec.Cells)
	end := posOff + 4*len(spec.Cells)
	if off+end > len(sector) {
		return 0, fmt.Errorf("PGC tables exceed sector")
	}

	sector[off+2] = byte(len(spec.Programs))
	sector[off+3] = byte(len(spec.Cells))
	timeBytes, err := encodeTime(spec.DurationTicks)
	if err != nil {
		return 0, err
	}
	copy(sector[off+4:off+8], timeBytes[:])
	put16(sector[off+0xE6:], uint16(pmapOff))
	put16(sector[off+0xE8:], uint16(playOff))
	put16(sector[off+0xEA:], uint16(posOff))

	for i, startCell := range spec.Programs {
		if startCell < 1 || startCell > len(spec.Cells) {
			return 0, fmt.Errorf("program %d starts at invalid cell %d", i+1, startCell)
		}
		sector[off+pmapOff+i] = byte(startCell)
	}
	for i, cell := range spec.Cells {
		if cell.FirstSector > cell.LastSector {
			return 0, fmt.Errorf("cell %d has reversed sector range", i+1)
		}
		p := off + playOff + i*24
		sector[p] = (cell.BlockMode&3)<<6 | (cell.BlockType&3)<<4
		timeBytes, err := encodeTime(cell.DurationTicks)
		if err != nil {
			return 0, fmt.Errorf("cell %d: %w", i+1, err)
		}
		copy(sector[p+4:p+8], timeBytes[:])
		put32(sector[p+8:], cell.FirstSector)
		put32(sector[p+12:], cell.FirstSector)
		put32(sector[p+16:], cell.LastSector)
		put32(sector[p+20:], cell.LastSector)
		q := off + posOff + i*4
		put16(sector[q:], cell.VOBID)
		sector[q+3] = cell.VOBCellID
	}
	return off + end, nil
}

func encodeTime(ticks int64) ([4]byte, error) {
	const frameTicks = int64(3600) // 25 fps
	if ticks < 0 || ticks%frameTicks != 0 {
		return [4]byte{}, fmt.Errorf("time %d ticks is not frame-aligned", ticks)
	}
	framesTotal := ticks / frameTicks
	frames := framesTotal % 25
	secondsTotal := ticks / 90000
	hour, minute, second := secondsTotal/3600, (secondsTotal/60)%60, secondsTotal%60
	if hour > 99 {
		return [4]byte{}, fmt.Errorf("time %d ticks exceeds 99 hours", ticks)
	}
	return [4]byte{
		toBCD(int(hour)),
		toBCD(int(minute)),
		toBCD(int(second)),
		toBCD(int(frames)),
	}, nil
}

func toBCD(n int) byte { return byte(n/10<<4 | n%10) }

func put16(b []byte, v uint16) { binary.BigEndian.PutUint16(b, v) }
func put32(b []byte, v uint32) { binary.BigEndian.PutUint32(b, v) }
