package vvc

import "fmt"

// PPS holds the pic_parameter_set fields needed for subpicture/slice analysis.
type PPS struct {
	ID             uint32
	SpsID          uint32
	MixedNaluTypes bool
	PicWidth       uint32
	PicHeight      uint32
	ConfWindow     bool
	ScalingWindow  bool
	OutputFlag     bool

	NoPicPartition         bool
	SubpicIDMappingPresent bool
	SubpicIDs              []uint32 // effective ids (overrides SPS mapping)

	Log2CtuSizeMinus5      uint32
	TileCols               []uint32 // derived column widths in CTUs
	TileRows               []uint32 // derived row heights in CTUs
	LoopFilterAcrossTiles  bool
	RectSlice              bool
	SingleSlicePerSubpic   bool
	LoopFilterAcrossSlices bool
}

// NumTiles returns the total number of tiles.
func (p *PPS) NumTiles() int { return len(p.TileCols) * len(p.TileRows) }

// ParsePPS parses the PPS RBSP through the slice-layout section.
// Only rectangular slices are supported; non-rectangular (raster-scan)
// slice layouts are rejected.
func ParsePPS(rbsp []byte, sps *SPS) (*PPS, error) {
	r := NewBitReader(rbsp)
	p := &PPS{}
	var err error
	ue := func() uint32 { v, e := r.UE(); err = firstErr(err, e); return v }
	u1 := func() bool { v, e := r.U(1); err = firstErr(err, e); return v == 1 }

	p.ID = ue()
	p.SpsID = ue()
	p.MixedNaluTypes = u1()
	p.PicWidth = ue()
	p.PicHeight = ue()
	p.ConfWindow = u1()
	if p.ConfWindow {
		ue()
		ue()
		ue()
		ue()
	}
	p.ScalingWindow = u1()
	if p.ScalingWindow {
		for i := 0; i < 4; i++ {
			if _, e := r.SE(); e != nil {
				return nil, e
			}
		}
	}
	p.OutputFlag = u1()
	p.NoPicPartition = u1()
	p.SubpicIDMappingPresent = u1()
	numSubpics := uint32(1)
	subpicIDLen := uint32(0)
	if sps != nil && sps.SubpicInfoPresent {
		numSubpics = uint32(len(sps.Subpics))
		subpicIDLen = sps.SubpicIDLen
	}
	if p.SubpicIDMappingPresent {
		if !p.NoPicPartition {
			numSubpics = ue() + 1
			subpicIDLen = ue() + 1
		}
		p.SubpicIDs = make([]uint32, numSubpics)
		for i := uint32(0); i < numSubpics; i++ {
			v, e := r.U(int(subpicIDLen))
			err = firstErr(err, e)
			p.SubpicIDs[i] = v
		}
	}
	if err != nil {
		return nil, fmt.Errorf("pps: %w", err)
	}
	if p.NoPicPartition {
		return p, nil
	}
	v, e := r.U(2)
	if e != nil {
		return nil, e
	}
	p.Log2CtuSizeMinus5 = v
	ctuSize := uint32(1) << (v + 5)
	picWCtbs := (p.PicWidth + ctuSize - 1) / ctuSize
	picHCtbs := (p.PicHeight + ctuSize - 1) / ctuSize
	numExpCols := ue()
	numExpRows := ue()
	expCols := make([]uint32, numExpCols+1)
	for i := range expCols {
		expCols[i] = ue() + 1
	}
	expRows := make([]uint32, numExpRows+1)
	for i := range expRows {
		expRows[i] = ue() + 1
	}
	if err != nil {
		return nil, fmt.Errorf("pps: %w", err)
	}
	p.TileCols = expandTileSizes(expCols, picWCtbs)
	p.TileRows = expandTileSizes(expRows, picHCtbs)
	if p.TileCols == nil || p.TileRows == nil {
		return nil, fmt.Errorf("pps: explicit tile sizes exceed picture CTB grid")
	}
	if p.NumTiles() > 1 {
		p.LoopFilterAcrossTiles = u1()
	}
	p.RectSlice = u1()
	if !p.RectSlice {
		return nil, fmt.Errorf("pps: non-rectangular (raster-scan) slices not supported")
	}
	p.SingleSlicePerSubpic = u1()
	if !p.SingleSlicePerSubpic {
		return nil, fmt.Errorf("pps: multiple slices per subpicture not supported")
	}
	numSlices := numSubpics
	if numSlices > 1 {
		p.LoopFilterAcrossSlices = u1()
	}
	if err != nil {
		return nil, fmt.Errorf("pps: %w", err)
	}
	return p, nil
}

// expandTileSizes derives the full tile column/row size list from the
// explicitly signalled sizes (H.266 6.5.2): remaining space is filled with
// copies of the last explicit size, plus a final remainder entry.
func expandTileSizes(exp []uint32, total uint32) []uint32 {
	var out []uint32
	var used uint32
	for _, sz := range exp {
		if used+sz > total {
			return nil
		}
		out = append(out, sz)
		used += sz
	}
	uniform := exp[len(exp)-1]
	for total-used >= uniform {
		out = append(out, uniform)
		used += uniform
	}
	if total-used > 0 {
		out = append(out, total-used)
	}
	return out
}

// TilesInSubpic counts the tiles whose area intersects the subpicture.
// With single_slice_per_subpic, that slice spans exactly these tiles.
func (p *PPS) TilesInSubpic(sp *SubpicInfo) int {
	count := 0
	var y uint32
	for _, rh := range p.TileRows {
		var x uint32
		for _, cw := range p.TileCols {
			if x < sp.CtuX+sp.CtuW && x+cw > sp.CtuX && y < sp.CtuY+sp.CtuH && y+rh > sp.CtuY {
				count++
			}
			x += cw
		}
		y += rh
	}
	return count
}
