package av1prefix

import "fmt"

const (
	maxTileWidth = 4096
	maxTileArea  = 4096 * 2304
	maxTileRows  = 64
	maxTileCols  = 64
)

type tileData struct {
	Number   int
	Col      int
	Row      int
	Offset   int
	Size     int
	Complete bool
}

type parsedTileGroup struct {
	Start       int
	End         int
	HeaderBytes int
	Tiles       []tileData
	Complete    bool
	Error       string
}

func parseTileInfo(r *bitReader, seq *sequenceInfo, frameWidth, frameHeight int) (tileLayout, error) {
	layout := tileLayout{Cols: 1, Rows: 1, TileSizeBytes: 1}
	miCols := 2 * ((frameWidth + 7) >> 3)
	miRows := 2 * ((frameHeight + 7) >> 3)
	sbShift := 4
	if seq.Use128x128Superblock {
		sbShift = 5
	}
	sbSize := sbShift + 2
	sbCols := (miCols + (1 << sbShift) - 1) >> sbShift
	sbRows := (miRows + (1 << sbShift) - 1) >> sbShift
	if sbCols == 0 || sbRows == 0 {
		return layout, fmt.Errorf("frame dimensions produce no superblocks")
	}

	maxTileWidthSb := maxTileWidth >> sbSize
	maxTileAreaSb := maxTileArea >> (2 * sbSize)
	minLog2TileCols := tileLog2(maxTileWidthSb, sbCols)
	maxLog2TileCols := tileLog2(1, minInt(sbCols, maxTileCols))
	maxLog2TileRows := tileLog2(1, minInt(sbRows, maxTileRows))
	minLog2Tiles := maxInt(minLog2TileCols, tileLog2(maxTileAreaSb, sbRows*sbCols))

	uniform, err := r.bit()
	if err != nil {
		return layout, err
	}
	if uniform == 1 {
		layout.ColsLog2 = minLog2TileCols
		for layout.ColsLog2 < maxLog2TileCols {
			increment, err := r.bit()
			if err != nil {
				return layout, err
			}
			if increment == 0 {
				break
			}
			layout.ColsLog2++
		}
		tileWidthSb := (sbCols + (1 << layout.ColsLog2) - 1) >> layout.ColsLog2
		layout.Cols = (sbCols + tileWidthSb - 1) / tileWidthSb

		minLog2TileRows := maxInt(minLog2Tiles-layout.ColsLog2, 0)
		layout.RowsLog2 = minLog2TileRows
		for layout.RowsLog2 < maxLog2TileRows {
			increment, err := r.bit()
			if err != nil {
				return layout, err
			}
			if increment == 0 {
				break
			}
			layout.RowsLog2++
		}
		tileHeightSb := (sbRows + (1 << layout.RowsLog2) - 1) >> layout.RowsLog2
		layout.Rows = (sbRows + tileHeightSb - 1) / tileHeightSb
	} else {
		widestTileSb := 0
		startSb := 0
		tileCols := 0
		for startSb < sbCols {
			if tileCols >= maxTileCols {
				return layout, fmt.Errorf("more than %d tile columns", maxTileCols)
			}
			maxWidth := minInt(sbCols-startSb, maxTileWidthSb)
			widthMinus1, err := r.ns(maxWidth)
			if err != nil {
				return layout, err
			}
			sizeSb := widthMinus1 + 1
			widestTileSb = maxInt(widestTileSb, sizeSb)
			startSb += sizeSb
			tileCols++
		}
		layout.Cols = tileCols
		layout.ColsLog2 = tileLog2(1, tileCols)
		if minLog2Tiles > 0 {
			maxTileAreaSb = (sbRows * sbCols) >> (minLog2Tiles + 1)
		} else {
			maxTileAreaSb = sbRows * sbCols
		}
		maxTileHeightSb := maxInt(maxTileAreaSb/widestTileSb, 1)
		startSb = 0
		tileRows := 0
		for startSb < sbRows {
			if tileRows >= maxTileRows {
				return layout, fmt.Errorf("more than %d tile rows", maxTileRows)
			}
			maxHeight := minInt(sbRows-startSb, maxTileHeightSb)
			heightMinus1, err := r.ns(maxHeight)
			if err != nil {
				return layout, err
			}
			startSb += heightMinus1 + 1
			tileRows++
		}
		layout.Rows = tileRows
		layout.RowsLog2 = tileLog2(1, tileRows)
	}

	if layout.ColsLog2 > 0 || layout.RowsLog2 > 0 {
		if err = r.skip(layout.ColsLog2 + layout.RowsLog2); err != nil { // context_update_tile_id
			return layout, err
		}
		sizeBytesMinus1, err := r.read(2)
		if err != nil {
			return layout, err
		}
		layout.TileSizeBytes = int(sizeBytesMinus1) + 1
	}
	return layout, nil
}

func parseTileGroup(payload []byte, layout tileLayout, payloadOffset int) parsedTileGroup {
	group := parsedTileGroup{Start: 0, End: layout.Cols*layout.Rows - 1}
	r := newBitReader(payload)
	numTiles := layout.Cols * layout.Rows
	if numTiles <= 0 {
		group.Error = "invalid tile layout"
		return group
	}
	if numTiles > 1 {
		present, err := r.bit()
		if err != nil {
			group.Error = err.Error()
			return group
		}
		if present == 1 {
			bits := layout.ColsLog2 + layout.RowsLog2
			start, err := r.read(bits)
			if err != nil {
				group.Error = err.Error()
				return group
			}
			end, err := r.read(bits)
			if err != nil {
				group.Error = err.Error()
				return group
			}
			group.Start = int(start)
			group.End = int(end)
		}
	}
	r.alignByte()
	group.HeaderBytes = r.bytesRead()
	if group.Start < 0 || group.End < group.Start || group.End >= numTiles {
		group.Error = fmt.Sprintf("invalid tile range [%d,%d] for %d tiles", group.Start, group.End, numTiles)
		return group
	}
	if group.HeaderBytes > len(payload) {
		group.Error = "truncated tile group header"
		return group
	}

	data := payload[group.HeaderBytes:]
	dataPos := 0
	for number := group.Start; number <= group.End; number++ {
		remainingTiles := group.End - number
		size := len(data) - dataPos
		if remainingTiles > 0 {
			if dataPos+layout.TileSizeBytes > len(data) {
				group.Error = fmt.Sprintf("truncated size for tile %d", number)
				return group
			}
			var sizeMinus1 int
			for i := 0; i < layout.TileSizeBytes; i++ {
				sizeMinus1 |= int(data[dataPos+i]) << (8 * i)
			}
			dataPos += layout.TileSizeBytes
			size = sizeMinus1 + 1
			if size > len(data)-dataPos {
				group.Error = fmt.Sprintf("tile %d needs %d bytes, only %d remain", number, size, len(data)-dataPos)
				return group
			}
		}
		row := number / layout.Cols
		col := number % layout.Cols
		group.Tiles = append(group.Tiles, tileData{
			Number:   number,
			Col:      col,
			Row:      row,
			Offset:   payloadOffset + group.HeaderBytes + dataPos,
			Size:     size,
			Complete: true,
		})
		dataPos += size
	}
	group.Complete = true
	return group
}

func tileLog2(blockSize, target int) int {
	k := 0
	for target > 0 && (blockSize<<k) < target {
		k++
	}
	return k
}
