// Package testfixture builds compact, structurally valid VTS IFO images for
// tests and examples. It is not part of the runtime parser.
package testfixture

import (
	"encoding/json"
	"fmt"
	"os"
)

type Spec struct {
	PTTSector      uint32  `json:"ptt_sector"`
	PGCITSector    uint32  `json:"pgcit_sector"`
	VTSLastSector  uint32  `json:"vts_last_sector"`
	TitleVOBSStart uint32  `json:"title_vobs_start_sector"`
	Titles         []Title `json:"titles"`
	PGCs           []PGC   `json:"pgcs"`
}

type Title struct {
	Parts []Part `json:"parts"`
}

type Part struct {
	PGCN uint16 `json:"pgcn"`
	PGN  uint16 `json:"pgn"`
}

type PGC struct {
	DurationTicks int64  `json:"duration_ticks"`
	Programs      []int  `json:"programs"`
	Cells         []Cell `json:"cells"`
}

type Cell struct {
	BlockMode     uint8  `json:"block_mode"`
	BlockType     uint8  `json:"block_type"`
	DurationTicks int64  `json:"duration_ticks"`
	FirstSector   uint32 `json:"first_sector"`
	LastSector    uint32 `json:"last_sector"`
	VOBID         uint16 `json:"vob_id"`
	VOBCellID     uint8  `json:"vob_cell_id"`
}

func Load(path string) (Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Spec{}, fmt.Errorf("testfixture: %w", err)
	}
	var spec Spec
	if err := json.Unmarshal(data, &spec); err != nil {
		return Spec{}, fmt.Errorf("testfixture: decode %s: %w", path, err)
	}
	return spec, nil
}

func BuildFile(specPath, outPath string) error {
	spec, err := Load(specPath)
	if err != nil {
		return err
	}
	data, err := Build(spec)
	if err != nil {
		return err
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return fmt.Errorf("testfixture: write %s: %w", outPath, err)
	}
	return nil
}
