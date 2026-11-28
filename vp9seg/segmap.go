package vp9seg

// Tracker carries the cross-frame state needed to reconstruct segmentation
// maps and per-block quantizers: persistent segment feature data, reference
// frame buffer sizes, and the previous frame's segment ID map.
//
// The previous map is only reused when the bitstream allows it. It is
// discarded whenever any of the following holds for the current frame
// (VP9 spec, setup_past_independence and the frame-size rules):
//   - the frame is a keyframe
//   - the frame is intra-only
//   - the frame uses error-resilient mode
//   - the frame dimensions differ from the previous frame
//
// In those cases blocks fall back to segment 0 instead of inheriting stale
// labels from an unrelated reference picture.
type Tracker struct {
	Seg  Segmentation
	Refs [8]RefFrame

	prevMap      []uint8
	prevW, prevH int
	prevValid    bool
	hasPrev      bool
}

// NewTracker returns a Tracker in the default past-independent state.
func NewTracker() *Tracker {
	return &Tracker{Seg: *NewSegmentation()}
}

// Frame represents one decoded frame's segmentation state. Segment IDs are
// filled in by calling ReadSegmentID for each 8x8 mode-info block in raster
// order while parsing the tile mode info.
type Frame struct {
	Header *FrameHeader

	tracker  *Tracker
	segMap   []uint8
	miCols   int
	miRows   int
	predRow  []uint8 // seg_id_predicted flags of the row above
	predLeft uint8   // seg_id_predicted flag of the block to the left
}

// ParseFrame parses the uncompressed header of the next frame, updates the
// persistent segmentation state, and prepares a Frame for segment ID
// decoding. For show_existing_frame headers the returned Frame has a nil
// map and Header.ShowExistingFrame set.
func (t *Tracker) ParseFrame(data []byte) (*Frame, error) {
	h, err := ParseFrameHeader(data, &t.Refs, &t.Seg)
	if err != nil {
		return nil, err
	}
	f := &Frame{Header: h, tracker: t}
	if h.ShowExistingFrame {
		return f, nil
	}
	if !t.hasPrev || t.prevW != h.Width || t.prevH != h.Height ||
		h.Keyframe() || h.IntraOnly || h.ErrorResilient {
		t.prevValid = false
	}
	f.miCols = h.MiCols()
	f.miRows = h.MiRows()
	f.segMap = make([]uint8, f.miCols*f.miRows)
	f.predRow = make([]uint8, f.miCols)
	return f, nil
}

// prevSegmentID returns the previous frame's segment ID at (miRow, miCol),
// or 0 when the previous map is not usable for this frame.
func (f *Frame) prevSegmentID(miRow, miCol int) int {
	t := f.tracker
	if !t.prevValid {
		return 0
	}
	return int(t.prevMap[miRow*f.miCols+miCol])
}

// ReadSegmentID decodes the segment ID of the 8x8 block at (miRow, miCol).
// It must be called in raster scan order. bd decodes from the tile's mode
// info; it is only consumed when the map is actually updated by this frame.
func (f *Frame) ReadSegmentID(bd *BoolDecoder, miRow, miCol int) int {
	seg := &f.tracker.Seg
	if miCol == 0 {
		f.predLeft = 0
	}
	id := 0
	switch {
	case !seg.Enabled:
		id = 0
	case !seg.UpdateMap:
		id = f.prevSegmentID(miRow, miCol)
	case seg.TemporalUpdate:
		ctx := int(f.predRow[miCol]) + int(f.predLeft)
		predicted := bd.Bool(seg.PredProbs[ctx])
		if predicted != 0 {
			id = f.prevSegmentID(miRow, miCol)
		} else {
			id = bd.Tree(segmentTree, seg.TreeProbs[:])
		}
		f.predRow[miCol] = uint8(predicted)
		f.predLeft = uint8(predicted)
	default:
		id = bd.Tree(segmentTree, seg.TreeProbs[:])
	}
	f.segMap[miRow*f.miCols+miCol] = uint8(id)
	return id
}

// SegmentID returns the decoded segment ID of the 8x8 block at
// (miRow, miCol).
func (f *Frame) SegmentID(miRow, miCol int) int {
	return int(f.segMap[miRow*f.miCols+miCol])
}

// QPAt returns the effective quantizer index of the 8x8 block at
// (miRow, miCol), combining the frame base_q_idx with the segment feature.
func (f *Frame) QPAt(miRow, miCol int) int {
	return f.tracker.Seg.QIndex(f.SegmentID(miRow, miCol), f.Header.BaseQIdx)
}

// QPMap reconstructs the per-block quantizer map (miRows*miCols entries,
// raster order) for the whole frame.
func (f *Frame) QPMap() []int {
	qp := make([]int, len(f.segMap))
	for i, id := range f.segMap {
		qp[i] = f.tracker.Seg.QIndex(int(id), f.Header.BaseQIdx)
	}
	return qp
}

// SegmentMap returns a copy of the frame's segment ID map.
func (f *Frame) SegmentMap() []uint8 {
	out := make([]uint8, len(f.segMap))
	copy(out, f.segMap)
	return out
}

// EndFrame finishes the frame: the current segment map becomes the
// reference for the next frame, and reference buffer slots marked by
// refresh_frame_flags adopt this frame's size. Call it after the frame has
// been fully decoded.
func (f *Frame) EndFrame() {
	t := f.tracker
	h := f.Header
	if h.ShowExistingFrame {
		return
	}
	t.prevMap = append(t.prevMap[:0], f.segMap...)
	t.prevW, t.prevH = h.Width, h.Height
	t.prevValid = true
	t.hasPrev = true
	for i := 0; i < 8; i++ {
		if h.RefreshFrameFlags&(1<<uint(i)) != 0 {
			t.Refs[i] = RefFrame{Width: h.Width, Height: h.Height, Valid: true}
		}
	}
}
