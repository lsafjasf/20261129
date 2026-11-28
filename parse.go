package dvdifo

import "fmt"

func parsePTT(data []byte, sector uint32) ([]Title, error) {
	base, err := sectorOffset(data, sector)
	if err != nil {
		return nil, fmt.Errorf("dvdifo: VTS_PTT_SRPT: %w", err)
	}
	if err := need(data, base, 8); err != nil {
		return nil, fmt.Errorf("dvdifo: VTS_PTT_SRPT header: %w", err)
	}
	nrTitles := int(be16(data[base:]))
	lastByte := be32(data[base+4:])
	if nrTitles == 0 {
		return nil, fmt.Errorf("dvdifo: VTS_PTT_SRPT has no titles")
	}
	last := int64(lastByte) + 1
	if last < int64(8+4*nrTitles) || last > int64(len(data)-base) {
		return nil, fmt.Errorf("dvdifo: invalid VTS_PTT_SRPT length %d", last)
	}

	offsets := make([]uint32, nrTitles)
	for i := range offsets {
		offsets[i] = be32(data[base+8+i*4:])
	}

	titles := make([]Title, nrTitles)
	for i := range titles {
		start := int64(offsets[i])
		end := last
		if i+1 < len(offsets) {
			end = int64(offsets[i+1])
		}
		if start < 8 || start > end || end > last {
			return nil, fmt.Errorf("dvdifo: title %d PTT range %d..%d is invalid", i+1, start, end)
		}
		if (end-start)%4 != 0 {
			return nil, fmt.Errorf("dvdifo: title %d PTT range is not entry-aligned", i+1)
		}

		count := int((end - start) / 4)
		parts := make([]PartOfTitle, count)
		for j := range parts {
			off := base + int(start) + j*4
			parts[j] = PartOfTitle{
				Number: j + 1,
				PGCN:   be16(data[off:]),
				PGN:    be16(data[off+2:]),
			}
			if parts[j].PGCN == 0 || parts[j].PGN == 0 {
				return nil, fmt.Errorf("dvdifo: title %d chapter %d has zero PGCN/PGN", i+1, j+1)
			}
		}
		titles[i] = Title{Number: i + 1, Parts: parts}
	}
	return titles, nil
}

func parsePGCIT(data []byte, sector uint32) ([]ProgramChain, error) {
	base, err := sectorOffset(data, sector)
	if err != nil {
		return nil, fmt.Errorf("dvdifo: VTS_PGCIT: %w", err)
	}
	if err := need(data, base, 8); err != nil {
		return nil, fmt.Errorf("dvdifo: VTS_PGCIT header: %w", err)
	}
	nrPGCs := int(be16(data[base:]))
	lastByte := be32(data[base+4:])
	if nrPGCs == 0 {
		return nil, fmt.Errorf("dvdifo: VTS_PGCIT has no PGCs")
	}
	last := int64(lastByte) + 1
	if last < int64(8+8*nrPGCs) || last > int64(len(data)-base) {
		return nil, fmt.Errorf("dvdifo: invalid VTS_PGCIT length %d", last)
	}

	pgcs := make([]ProgramChain, nrPGCs)
	for i := range pgcs {
		ptr := base + 8 + i*8
		start := int(be32(data[ptr+4:]))
		if start <= 0 || int64(start) >= int64(len(data)-base) {
			return nil, fmt.Errorf("dvdifo: PGC %d starts outside VTS_PGCIT", i+1)
		}
		pgc, err := parsePGC(data, base+start, i+1)
		if err != nil {
			return nil, err
		}
		pgcs[i] = pgc
	}
	return pgcs, nil
}

func parsePGC(data []byte, off, number int) (ProgramChain, error) {
	if err := need(data, off, pgcSize); err != nil {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d: %w", number, err)
	}
	duration, err := parseDVDTime(data[off+4:])
	if err != nil {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d: %w", number, err)
	}
	nrPrograms := int(data[off+2])
	nrCells := int(data[off+3])
	pmapOff := int(be16(data[off+0xE6:]))
	playOff := int(be16(data[off+0xE8:]))
	posOff := int(be16(data[off+0xEA:]))

	pgc := ProgramChain{
		Number:   number,
		Duration: duration,
		Programs: make([]Program, nrPrograms),
		Cells:    make([]Cell, nrCells),
	}
	if nrPrograms == 0 && nrCells == 0 {
		return pgc, nil
	}
	if nrPrograms == 0 || nrCells == 0 {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d mixes zero and non-zero program/cell counts", number)
	}
	if pmapOff == 0 || playOff == 0 || posOff == 0 {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d has a zero program/cell table offset", number)
	}
	if err := need(data, off+pmapOff, nrPrograms); err != nil {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d program map: %w", number, err)
	}
	if err := need(data, off+playOff, nrCells*cellSize); err != nil {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d cell playback: %w", number, err)
	}
	if err := need(data, off+posOff, nrCells*4); err != nil {
		return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d cell position: %w", number, err)
	}

	for i := range pgc.Programs {
		startCell := int(data[off+pmapOff+i])
		if startCell < 1 || startCell > nrCells {
			return ProgramChain{}, fmt.Errorf(
				"dvdifo: PGC %d program %d starts at invalid cell %d", number, i+1, startCell)
		}
		pgc.Programs[i] = Program{Number: i + 1, StartCell: startCell}
	}
	for i := range pgc.Cells {
		cell, err := parseCell(data, off+playOff+i*cellSize, off+posOff+i*4, i+1)
		if err != nil {
			return ProgramChain{}, fmt.Errorf("dvdifo: PGC %d: %w", number, err)
		}
		pgc.Cells[i] = cell
	}
	return pgc, nil
}

func parseCell(data []byte, playOff, posOff, number int) (Cell, error) {
	duration, err := parseDVDTime(data[playOff+4:])
	if err != nil {
		return Cell{}, fmt.Errorf("cell %d: %w", number, err)
	}
	cell := Cell{
		Number:      number,
		BlockMode:   BlockMode((data[playOff] >> 6) & 0x03),
		BlockType:   BlockType((data[playOff] >> 4) & 0x03),
		Duration:    duration,
		FirstSector: VOBSector(be32(data[playOff+8:])),
		LastSector:  VOBSector(be32(data[playOff+20:])),
		VOBID:       be16(data[posOff:]),
		VOBcellID:   data[posOff+3],
	}
	if cell.FirstSector > cell.LastSector {
		return Cell{}, fmt.Errorf(
			"cell %d first sector %d is after last sector %d",
			number, cell.FirstSector, cell.LastSector)
	}
	return cell, nil
}
