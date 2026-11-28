package dvdifo

import "fmt"

// VideoObject is the physical playback address of a resolved chapter. The
// sector fields are VOB sectors, not elapsed time.
type VideoObject struct {
	VOBID       uint16    `json:"vob_id"`
	CellID      uint8     `json:"cell_id"`
	FirstSector VOBSector `json:"first_sector"`
	LastSector  VOBSector `json:"last_sector"`
}

// ChapterTarget is a chapter resolved through the IFO navigation tables.
// StartTime is a position on the canonical (angle 1) timeline. Seek to VOB
// directly; do not interpret StartTime as a sector address.
type ChapterTarget struct {
	Title         int         `json:"title"`
	Chapter       int         `json:"chapter"`
	Angle         int         `json:"angle"`
	AngleCount    int         `json:"angle_count"`
	PGCN          int         `json:"pgcn"`
	PGN           int         `json:"pgn"`
	CanonicalCell int         `json:"canonical_cell"`
	Cell          int         `json:"cell"`
	StartTime     Duration    `json:"start_time"`
	VOB           VideoObject `json:"vob"`
}

// ResolveChapter resolves a one-based title/chapter pair and selected angle.
func (ifo *IFO) ResolveChapter(title, chapter, angle int) (ChapterTarget, error) {
	if title < 1 || title > len(ifo.Titles) {
		return ChapterTarget{}, fmt.Errorf("dvdifo: title %d out of range", title)
	}
	if angle < 1 {
		return ChapterTarget{}, fmt.Errorf("dvdifo: angle %d must be at least 1", angle)
	}
	t := &ifo.Titles[title-1]
	if chapter < 1 || chapter > len(t.Parts) {
		return ChapterTarget{}, fmt.Errorf("dvdifo: title %d chapter %d out of range", title, chapter)
	}
	part := t.Parts[chapter-1]
	pgc, err := ifo.findPGC(int(part.PGCN))
	if err != nil {
		return ChapterTarget{}, fmt.Errorf("dvdifo: title %d chapter %d: %w", title, chapter, err)
	}
	program, err := pgc.program(int(part.PGN))
	if err != nil {
		return ChapterTarget{}, fmt.Errorf("dvdifo: title %d chapter %d: %w", title, chapter, err)
	}

	canonicalCell := program.StartCell
	titleAngles := ifo.titleAngleCount(t)
	cell, err := pgc.cellForAngle(canonicalCell, angle, titleAngles)
	if err != nil {
		return ChapterTarget{}, fmt.Errorf("dvdifo: title %d chapter %d: %w", title, chapter, err)
	}
	startTime, err := pgc.timeAtCell(canonicalCell)
	if err != nil {
		return ChapterTarget{}, fmt.Errorf("dvdifo: title %d chapter %d: %w", title, chapter, err)
	}
	return ChapterTarget{
		Title:         title,
		Chapter:       chapter,
		Angle:         angle,
		AngleCount:    titleAngles,
		PGCN:          pgc.Number,
		PGN:           program.Number,
		CanonicalCell: canonicalCell,
		Cell:          cell.Number,
		StartTime:     startTime,
		VOB: VideoObject{
			VOBID:       cell.VOBID,
			CellID:      cell.VOBcellID,
			FirstSector: cell.FirstSector,
			LastSector:  cell.LastSector,
		},
	}, nil
}

// Chapters resolves every chapter in a title at angle 1.
func (ifo *IFO) Chapters(title int) ([]ChapterTarget, error) {
	if title < 1 || title > len(ifo.Titles) {
		return nil, fmt.Errorf("dvdifo: title %d out of range", title)
	}
	out := make([]ChapterTarget, len(ifo.Titles[title-1].Parts))
	for i := range out {
		target, err := ifo.ResolveChapter(title, i+1, 1)
		if err != nil {
			return nil, err
		}
		out[i] = target
	}
	return out, nil
}

func (ifo *IFO) findPGC(number int) (*ProgramChain, error) {
	for i := range ifo.PGCs {
		if ifo.PGCs[i].Number == number {
			return &ifo.PGCs[i], nil
		}
	}
	return nil, fmt.Errorf("PGC %d not found", number)
}

func (ifo *IFO) titleAngleCount(title *Title) int {
	max := 1
	for i := range title.Parts {
		pgc, err := ifo.findPGC(int(title.Parts[i].PGCN))
		if err != nil {
			continue
		}
		if count := pgc.maxAngleCount(); count > max {
			max = count
		}
	}
	return max
}

func (pgc *ProgramChain) program(number int) (*Program, error) {
	if number < 1 || number > len(pgc.Programs) {
		return nil, fmt.Errorf("program %d out of range in PGC %d", number, pgc.Number)
	}
	return &pgc.Programs[number-1], nil
}

func (pgc *ProgramChain) cell(number int) (*Cell, error) {
	if number < 1 || number > len(pgc.Cells) {
		return nil, fmt.Errorf("cell %d out of range in PGC %d", number, pgc.Number)
	}
	return &pgc.Cells[number-1], nil
}

// cellForAngle selects the cell for an angle. When a chapter starts at the
// first cell of an angle block, the angle cells are contiguous and the chosen
// angle is firstCell+angle-1. A chapter before an angle block is angle-neutral.
func (pgc *ProgramChain) cellForAngle(firstCell, angle, titleAngles int) (*Cell, error) {
	cell, err := pgc.cell(firstCell)
	if err != nil {
		return nil, err
	}
	if cell.BlockType != BlockAngle || cell.BlockMode == BlockNotInBlock {
		if angle > titleAngles {
			return nil, fmt.Errorf("angle %d out of range (title has %d)", angle, titleAngles)
		}
		return cell, nil
	}
	if cell.BlockMode != BlockFirstCell {
		return nil, fmt.Errorf("program starts inside angle block at cell %d", firstCell)
	}

	count, err := pgc.angleCount(firstCell)
	if err != nil {
		return nil, err
	}
	if angle > count {
		return nil, fmt.Errorf("angle %d out of range (chapter has %d)", angle, count)
	}
	selected, err := pgc.cell(firstCell + angle - 1)
	if err != nil {
		return nil, err
	}
	if selected.BlockType != BlockAngle {
		return nil, fmt.Errorf("cell %d is not part of angle block", selected.Number)
	}
	return selected, nil
}

func (pgc *ProgramChain) maxAngleCount() int {
	max := 1
	for i := 0; i < len(pgc.Cells); i++ {
		cell := &pgc.Cells[i]
		if cell.BlockType != BlockAngle || cell.BlockMode != BlockFirstCell {
			continue
		}
		if count, err := pgc.angleCount(cell.Number); err == nil && count > max {
			max = count
		}
	}
	return max
}

func (pgc *ProgramChain) angleCount(firstCell int) (int, error) {
	count := 0
	for i := firstCell - 1; i < len(pgc.Cells); i++ {
		cell := &pgc.Cells[i]
		if cell.BlockType != BlockAngle || cell.BlockMode == BlockNotInBlock {
			break
		}
		count++
		if cell.BlockMode == BlockLastCell {
			return count, nil
		}
	}
	return 0, fmt.Errorf("angle block starting at cell %d has no last cell", firstCell)
}

// timeAtCell sums preceding cells on the canonical angle timeline. Alternate
// angle cells are skipped once, so their duplicated duration is not added.
func (pgc *ProgramChain) timeAtCell(cellNumber int) (Duration, error) {
	if _, err := pgc.cell(cellNumber); err != nil {
		return 0, err
	}
	var total Duration
	for i := 0; i < cellNumber-1; i++ {
		cell := &pgc.Cells[i]
		if cell.BlockType == BlockAngle && cell.BlockMode != BlockFirstCell {
			continue
		}
		total += cell.Duration
	}
	return total, nil
}
