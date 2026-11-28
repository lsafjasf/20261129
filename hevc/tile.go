package hevc

import (
	"fmt"
)

type TileGrid struct {
	SPS *SPS
	PPS *PPS

	PicWidthInCtbsY  uint32
	PicHeightInCtbsY uint32
	PicSizeInCtbsY   uint32
	Columns          uint32
	Rows             uint32

	ColumnWidth     []uint32
	RowHeight       []uint32
	ColumnBoundary  []uint32
	RowBoundary     []uint32
	ColumnWidthLuma []uint32
	RowHeightLuma   []uint32
	CtbAddrRsToTs   []uint32
	CtbAddrTsToRs   []uint32
	TileIDAtTs      []uint32
}

type TilePosition struct {
	Index  uint32
	Column uint32
	Row    uint32
}

func NewTileGrid(sps *SPS, pps *PPS) (*TileGrid, error) {
	if sps == nil || pps == nil {
		return nil, fmt.Errorf("nil SPS or PPS")
	}
	g := &TileGrid{
		SPS:              sps,
		PPS:              pps,
		PicWidthInCtbsY:  sps.PicWidthInCtbsY,
		PicHeightInCtbsY: sps.PicHeightInCtbsY,
		PicSizeInCtbsY:   sps.PicSizeInCtbsY,
		Columns:          pps.TileColumnCount(),
		Rows:             pps.TileRowCount(),
		ColumnWidth:      append([]uint32(nil), pps.ColumnWidth...),
		RowHeight:        append([]uint32(nil), pps.RowHeight...),
	}
	if g.PicSizeInCtbsY == 0 {
		return nil, fmt.Errorf("zero CTB picture size")
	}
	g.ColumnBoundary = make([]uint32, len(g.ColumnWidth)+1)
	for i, w := range g.ColumnWidth {
		if w == 0 {
			return nil, fmt.Errorf("zero-width tile column %d", i)
		}
		g.ColumnBoundary[i+1] = g.ColumnBoundary[i] + w
	}
	g.RowBoundary = make([]uint32, len(g.RowHeight)+1)
	for i, h := range g.RowHeight {
		if h == 0 {
			return nil, fmt.Errorf("zero-height tile row %d", i)
		}
		g.RowBoundary[i+1] = g.RowBoundary[i] + h
	}
	if g.ColumnBoundary[len(g.ColumnBoundary)-1] != g.PicWidthInCtbsY ||
		g.RowBoundary[len(g.RowBoundary)-1] != g.PicHeightInCtbsY {
		return nil, fmt.Errorf("tile widths/heights do not cover the CTB picture")
	}
	ctbSize := uint32(1) << sps.CtbLog2SizeY
	g.ColumnWidthLuma = make([]uint32, len(g.ColumnWidth))
	for i, w := range g.ColumnWidth {
		g.ColumnWidthLuma[i] = w * ctbSize
	}
	g.RowHeightLuma = make([]uint32, len(g.RowHeight))
	for i, h := range g.RowHeight {
		g.RowHeightLuma[i] = h * ctbSize
	}
	g.CtbAddrRsToTs = make([]uint32, g.PicSizeInCtbsY)
	g.CtbAddrTsToRs = make([]uint32, g.PicSizeInCtbsY)
	g.TileIDAtTs = make([]uint32, g.PicSizeInCtbsY)
	for rs := uint32(0); rs < g.PicSizeInCtbsY; rs++ {
		x := rs % g.PicWidthInCtbsY
		y := rs / g.PicWidthInCtbsY
		tx := uint32(0)
		for tx+1 < uint32(len(g.ColumnBoundary)) && x >= g.ColumnBoundary[tx+1] {
			tx++
		}
		ty := uint32(0)
		for ty+1 < uint32(len(g.RowBoundary)) && y >= g.RowBoundary[ty+1] {
			ty++
		}
		ts := uint32(0)
		for i := uint32(0); i < tx; i++ {
			ts += g.RowHeight[ty] * g.ColumnWidth[i]
		}
		for j := uint32(0); j < ty; j++ {
			ts += g.PicWidthInCtbsY * g.RowHeight[j]
		}
		ts += (y-g.RowBoundary[ty])*g.ColumnWidth[tx] + x - g.ColumnBoundary[tx]
		g.CtbAddrRsToTs[rs] = ts
		g.CtbAddrTsToRs[ts] = rs
		g.TileIDAtTs[ts] = ty*g.Columns + tx
	}
	return g, nil
}

func (g *TileGrid) TileAtCTB(rs uint32) (TilePosition, error) {
	if rs >= g.PicSizeInCtbsY {
		return TilePosition{}, fmt.Errorf("CTB address %d is outside picture (%d CTBs)", rs, g.PicSizeInCtbsY)
	}
	ts := g.CtbAddrRsToTs[rs]
	id := g.TileIDAtTs[ts]
	return TilePosition{Index: id, Column: id % g.Columns, Row: id / g.Columns}, nil
}

func (g *TileGrid) TileAtTileScan(ts uint32) (TilePosition, error) {
	if ts >= g.PicSizeInCtbsY {
		return TilePosition{}, fmt.Errorf("tile-scan address %d is outside picture", ts)
	}
	id := g.TileIDAtTs[ts]
	return TilePosition{Index: id, Column: id % g.Columns, Row: id / g.Columns}, nil
}

func (g *TileGrid) TileBounds(id uint32) (x0, y0, x1, y1 uint32, ok bool) {
	if id >= g.Columns*g.Rows {
		return 0, 0, 0, 0, false
	}
	col, row := id%g.Columns, id/g.Columns
	return g.ColumnBoundary[col], g.RowBoundary[row],
		g.ColumnBoundary[col+1], g.RowBoundary[row+1], true
}

func (g *TileGrid) TileLumaBounds(id uint32) (x0, y0, x1, y1 uint32, ok bool) {
	if id >= g.Columns*g.Rows {
		return 0, 0, 0, 0, false
	}
	col, row := id%g.Columns, id/g.Columns
	return g.ColumnBoundary[col] * (uint32(1) << g.SPS.CtbLog2SizeY),
		g.RowBoundary[row] * (uint32(1) << g.SPS.CtbLog2SizeY),
		g.ColumnBoundary[col+1] * (uint32(1) << g.SPS.CtbLog2SizeY),
		g.RowBoundary[row+1] * (uint32(1) << g.SPS.CtbLog2SizeY), true
}

func (g *TileGrid) FirstCTBInTile(id uint32) (uint32, error) {
	x0, y0, _, _, ok := g.TileBounds(id)
	if !ok {
		return 0, fmt.Errorf("tile index %d is outside %dx%d grid", id, g.Columns, g.Rows)
	}
	return y0*g.PicWidthInCtbsY + x0, nil
}

func (g *TileGrid) CountCTBsInTiles(tiles map[uint32]struct{}) uint32 {
	var n uint32
	for id := range tiles {
		x0, y0, x1, y1, ok := g.TileBounds(id)
		if !ok {
			continue
		}
		n += (x1 - x0) * (y1 - y0)
	}
	return n
}

func (g *TileGrid) TileRectangle(topLeft, bottomRight uint32) ([]uint32, error) {
	if topLeft >= g.Columns*g.Rows || bottomRight >= g.Columns*g.Rows {
		return nil, fmt.Errorf("tile rectangle %d..%d is outside grid", topLeft, bottomRight)
	}
	c0, r0 := topLeft%g.Columns, topLeft/g.Columns
	c1, r1 := bottomRight%g.Columns, bottomRight/g.Columns
	if c0 > c1 || r0 > r1 {
		return nil, fmt.Errorf("tile rectangle top-left %d is after bottom-right %d", topLeft, bottomRight)
	}
	tiles := make([]uint32, 0, (c1-c0+1)*(r1-r0+1))
	for r := r0; r <= r1; r++ {
		for c := c0; c <= c1; c++ {
			tiles = append(tiles, r*g.Columns+c)
		}
	}
	return tiles, nil
}
