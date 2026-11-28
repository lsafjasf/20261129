// Package dvdifo parses the title/chapter-facing parts of a DVD-Video VTS
// IFO file. It is deliberately small: it reads PTT search pointers, PGCs,
// program maps, and cell tables, but not menus or video streams.
package dvdifo

import (
	"errors"
	"fmt"
	"io"
	"os"
)

const (
	dvdSectorSize = 2048
	pgcSize       = 236
	cellSize      = 24
)

// VOBSector is a logical sector number relative to the start of the title's
// VOB set (VTS_TT_VOBS). It is never a playback time and must not be used as
// one.
type VOBSector uint32

// BlockMode describes a cell's position in an angle/interleaved block.
type BlockMode uint8

const (
	BlockNotInBlock BlockMode = 0
	BlockFirstCell  BlockMode = 1
	BlockMiddleCell BlockMode = 2
	BlockLastCell   BlockMode = 3
)

// BlockType identifies the kind of cell block. Only angle blocks are relevant
// to chapter seeking in this package.
type BlockType uint8

const (
	BlockNone  BlockType = 0
	BlockAngle BlockType = 1
)

// Cell is one PGC cell playback entry joined with its cell position entry.
type Cell struct {
	Number      int       `json:"number"`
	VOBID       uint16    `json:"vob_id"`
	VOBcellID   uint8     `json:"vob_cell_id"`
	BlockMode   BlockMode `json:"block_mode"`
	BlockType   BlockType `json:"block_type"`
	Duration    Duration  `json:"duration"`
	FirstSector VOBSector `json:"first_sector"`
	LastSector  VOBSector `json:"last_sector"`
}

// Program maps a program (a chapter within a PGC) to its first cell. Cell
// numbers are one-based, matching DVD structures and PTT program numbers.
type Program struct {
	Number    int `json:"number"`
	StartCell int `json:"start_cell"`
}

// ProgramChain is the subset of a PGC needed to resolve chapter starts.
type ProgramChain struct {
	Number   int       `json:"number"`
	Duration Duration  `json:"duration"`
	Programs []Program `json:"programs"`
	Cells    []Cell    `json:"cells"`
}

// PartOfTitle is one PTT chapter entry. It names a program in a PGC, not a
// byte offset and not a time.
type PartOfTitle struct {
	Number int    `json:"number"`
	PGCN   uint16 `json:"pgcn"`
	PGN    uint16 `json:"pgn"`
}

// Title is one VTS title and its PTT chapter list.
type Title struct {
	Number int           `json:"number"`
	Parts  []PartOfTitle `json:"parts"`
}

// IFO is the parsed navigation subset of a VTS IFO.
type IFO struct {
	VTSLastSector  uint32         `json:"vts_last_sector"`
	TitleVOBSStart uint32         `json:"title_vobs_start_sector"`
	Titles         []Title        `json:"titles"`
	PGCs           []ProgramChain `json:"pgcs"`
}

// Parse parses a complete VTS IFO image from memory.
func Parse(data []byte) (*IFO, error) {
	if len(data) < 0xC0+4 {
		return nil, errors.New("dvdifo: IFO is too short for VTSI_MAT")
	}
	if string(data[:12]) != "DVDVIDEO-VTS" {
		return nil, errors.New("dvdifo: missing DVDVIDEO-VTS identifier")
	}

	ifo := &IFO{
		VTSLastSector:  be32(data[0x0C:]),
		TitleVOBSStart: be32(data[0xC4:]),
	}
	pttSector := be32(data[0xC8:])
	pgcitSector := be32(data[0xCC:])
	if pttSector == 0 {
		return nil, errors.New("dvdifo: VTS_PTT_SRPT pointer is zero")
	}
	if pgcitSector == 0 {
		return nil, errors.New("dvdifo: VTS_PGCIT pointer is zero")
	}

	titles, err := parsePTT(data, pttSector)
	if err != nil {
		return nil, err
	}
	pgcs, err := parsePGCIT(data, pgcitSector)
	if err != nil {
		return nil, err
	}
	ifo.Titles = titles
	ifo.PGCs = pgcs
	return ifo, nil
}

// Open parses a VTS IFO file. VOB files are intentionally not opened.
func Open(path string) (*IFO, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("dvdifo: read %s: %w", path, err)
	}
	return Parse(data)
}

// WriteJSON is a convenience for command-line use.
func WriteJSON(w io.Writer, ifo *IFO) error {
	return writeJSON(w, ifo)
}

func sectorOffset(data []byte, sector uint32) (int, error) {
	off := uint64(sector) * dvdSectorSize
	if off > uint64(len(data)) || off+8 > uint64(len(data)) {
		return 0, fmt.Errorf("dvdifo: sector %d is outside IFO", sector)
	}
	return int(off), nil
}

func need(data []byte, off, size int) error {
	if off < 0 || size < 0 || off > len(data) || size > len(data)-off {
		return fmt.Errorf("dvdifo: truncated structure at 0x%x (need %d bytes)", off, size)
	}
	return nil
}

func be16(b []byte) uint16 { return uint16(b[0])<<8 | uint16(b[1]) }
func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}
