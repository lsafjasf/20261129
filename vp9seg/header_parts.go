package vp9seg

import "errors"

// frameSyncCode is the 24-bit sync code 0x498342 present in keyframes and
// intra-only frames.
const frameSyncCode = 0x498342

func (h *FrameHeader) parseSyncCode(r *bitReader) error {
	sync, err := r.Bits(24)
	if err != nil {
		return err
	}
	if sync != frameSyncCode {
		return errors.New("vp9seg: invalid frame sync code")
	}
	return nil
}

func (h *FrameHeader) parseColorConfig(r *bitReader) error {
	h.BitDepth = 8
	if h.Profile >= 2 {
		b, err := r.Bit()
		if err != nil {
			return err
		}
		if b != 0 {
			h.BitDepth = 12
		} else {
			h.BitDepth = 10
		}
	}
	cs, err := r.Bits(3)
	if err != nil {
		return err
	}
	h.ColorSpace = int(cs)
	h.SubsamplingX, h.SubsamplingY = false, false
	if h.ColorSpace != ColorSpaceSRGB {
		cr, err := r.Bit()
		if err != nil {
			return err
		}
		h.ColorRange = cr != 0
		if h.Profile == 1 || h.Profile == 3 {
			sx, err := r.Bit()
			if err != nil {
				return err
			}
			sy, err := r.Bit()
			if err != nil {
				return err
			}
			h.SubsamplingX, h.SubsamplingY = sx != 0, sy != 0
			if _, err := r.Bits(1); err != nil { // reserved_zero
				return err
			}
		}
	} else {
		h.ColorRange = true
		if h.Profile == 1 || h.Profile == 3 {
			if _, err := r.Bits(1); err != nil { // reserved_zero
				return err
			}
		}
	}
	return nil
}

func (h *FrameHeader) parseFrameSize(r *bitReader) error {
	w, err := r.Bits(16)
	if err != nil {
		return err
	}
	hgt, err := r.Bits(16)
	if err != nil {
		return err
	}
	h.Width = int(w) + 1
	h.Height = int(hgt) + 1
	return nil
}

func (h *FrameHeader) parseRenderSize(r *bitReader) error {
	diff, err := r.Bit()
	if err != nil {
		return err
	}
	h.RenderWidth, h.RenderHeight = h.Width, h.Height
	if diff != 0 {
		w, err := r.Bits(16)
		if err != nil {
			return err
		}
		hgt, err := r.Bits(16)
		if err != nil {
			return err
		}
		h.RenderWidth = int(w) + 1
		h.RenderHeight = int(hgt) + 1
	}
	return nil
}

// parseInter parses the non-keyframe branch of the uncompressed header
// (intra-only and inter frames).
func (h *FrameHeader) parseInter(r *bitReader, refs *[8]RefFrame) error {
	if !h.ShowFrame {
		io, err := r.Bit()
		if err != nil {
			return err
		}
		h.IntraOnly = io != 0
	}
	if !h.ErrorResilient {
		rc, err := r.Bits(2)
		if err != nil {
			return err
		}
		h.ResetFrameContext = int(rc)
	}
	if h.IntraOnly {
		if err := h.parseSyncCode(r); err != nil {
			return err
		}
		if h.Profile > 0 {
			if err := h.parseColorConfig(r); err != nil {
				return err
			}
		}
		rf, err := r.Bits(8)
		if err != nil {
			return err
		}
		h.RefreshFrameFlags = uint8(rf)
		if err := h.parseFrameSize(r); err != nil {
			return err
		}
		return h.parseRenderSize(r)
	}
	rf, err := r.Bits(8)
	if err != nil {
		return err
	}
	h.RefreshFrameFlags = uint8(rf)
	for i := 0; i < 3; i++ {
		idx, err := r.Bits(3)
		if err != nil {
			return err
		}
		h.RefFrameIdx[i] = int(idx)
		sb, err := r.Bit()
		if err != nil {
			return err
		}
		h.RefFrameSignBias[i] = sb != 0
	}
	if err := h.parseFrameSizeWithRefs(r, refs); err != nil {
		return err
	}
	if err := h.parseRenderSize(r); err != nil {
		return err
	}
	hp, err := r.Bit()
	if err != nil {
		return err
	}
	h.AllowHighPrecisionMV = hp != 0
	sw, err := r.Bit()
	if err != nil {
		return err
	}
	h.InterpFilterSwitchable = sw != 0
	if !h.InterpFilterSwitchable {
		f, err := r.Bits(2)
		if err != nil {
			return err
		}
		h.RawInterpFilter = int(f)
	}
	return nil
}

func (h *FrameHeader) parseFrameSizeWithRefs(r *bitReader, refs *[8]RefFrame) error {
	found := false
	for i := 0; i < 3; i++ {
		b, err := r.Bit()
		if err != nil {
			return err
		}
		if b != 0 {
			if refs == nil {
				return errors.New("vp9seg: frame size references a ref slot but no ref state was provided")
			}
			ref := refs[h.RefFrameIdx[i]]
			if !ref.Valid {
				return errors.New("vp9seg: frame size references an invalid ref slot")
			}
			h.Width, h.Height = ref.Width, ref.Height
			found = true
			break
		}
	}
	if !found {
		return h.parseFrameSize(r)
	}
	return nil
}

func (h *FrameHeader) parseLoopFilter(r *bitReader) error {
	lvl, err := r.Bits(6)
	if err != nil {
		return err
	}
	h.LoopFilterLevel = int(lvl)
	sh, err := r.Bits(3)
	if err != nil {
		return err
	}
	h.LoopFilterSharpness = int(sh)
	de, err := r.Bit()
	if err != nil {
		return err
	}
	h.LFDeltaEnabled = de != 0
	if !h.LFDeltaEnabled {
		return nil
	}
	du, err := r.Bit()
	if err != nil {
		return err
	}
	if du == 0 {
		return nil
	}
	for i := 0; i < 4; i++ {
		u, err := r.Bit()
		if err != nil {
			return err
		}
		if u != 0 {
			v, err := r.SignedBits(6)
			if err != nil {
				return err
			}
			h.LFRefDeltas[i] = v
		}
	}
	for i := 0; i < 2; i++ {
		u, err := r.Bit()
		if err != nil {
			return err
		}
		if u != 0 {
			v, err := r.SignedBits(6)
			if err != nil {
				return err
			}
			h.LFModeDeltas[i] = v
		}
	}
	return nil
}

func (h *FrameHeader) parseQuantization(r *bitReader) error {
	q, err := r.Bits(8)
	if err != nil {
		return err
	}
	h.BaseQIdx = int(q)
	if h.DeltaQYDC, err = readDeltaQ(r); err != nil {
		return err
	}
	if h.DeltaQUVDC, err = readDeltaQ(r); err != nil {
		return err
	}
	if h.DeltaQUVAC, err = readDeltaQ(r); err != nil {
		return err
	}
	return nil
}

func readDeltaQ(r *bitReader) (int, error) {
	coded, err := r.Bit()
	if err != nil {
		return 0, err
	}
	if coded == 0 {
		return 0, nil
	}
	return r.SignedBits(4)
}

// parseTileInfo reads tile column/row log2 counts (VP9 spec 6.3).
func (h *FrameHeader) parseTileInfo(r *bitReader) error {
	sbCols := (h.MiCols() + 7) >> 3
	minLog2 := 0
	for (64 << minLog2) < sbCols {
		minLog2++
	}
	maxLog2 := 0
	for (sbCols >> (maxLog2 + 1)) >= 64 {
		maxLog2++
	}
	h.TileColsLog2 = minLog2
	for h.TileColsLog2 < maxLog2 {
		inc, err := r.Bit()
		if err != nil {
			return err
		}
		if inc == 0 {
			break
		}
		h.TileColsLog2++
	}
	rows, err := r.Bit()
	if err != nil {
		return err
	}
	h.TileRowsLog2 = rows
	if rows != 0 {
		inc, err := r.Bit()
		if err != nil {
			return err
		}
		h.TileRowsLog2 += inc
	}
	return nil
}
