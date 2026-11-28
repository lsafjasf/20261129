package av1

import (
	"fmt"

	"av1grain/internal/bitio"
)

func parseTiling(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader) error {
	uniform := r.Bit() != 0
	sbSize := 64 << boolBit(seq.Superblock128)
	sbLog2 := 6 + boolBit(seq.Superblock128)
	sbw := (hdr.codedWidth + sbSize - 1) >> sbLog2
	sbh := (hdr.Height + sbSize - 1) >> sbLog2
	if sbw <= 0 || sbh <= 0 {
		return fmt.Errorf("invalid frame dimensions %dx%d", hdr.Width, hdr.Height)
	}
	maxTileWidthSB := 4096 >> sbLog2
	maxTileAreaSB := 4096 * 2304 >> (2 * sbLog2)
	minLog2Cols := tileLog2(maxTileWidthSB, sbw)
	maxLog2Cols := tileLog2(1, min(sbw, 64))
	maxLog2Rows := tileLog2(1, min(sbh, 64))
	minLog2Tiles := max(tileLog2(maxTileAreaSB, sbw*sbh), minLog2Cols)

	log2Cols, cols, log2Rows, rows := 0, 0, 0, 0
	if uniform {
		for log2Cols = minLog2Cols; log2Cols < maxLog2Cols && r.Bit() != 0; log2Cols++ {
		}
		tileW := 1 + ((sbw - 1) >> log2Cols)
		cols = (sbw + tileW - 1) / tileW
		minLog2Rows := max(minLog2Tiles-log2Cols, 0)
		for log2Rows = minLog2Rows; log2Rows < maxLog2Rows && r.Bit() != 0; log2Rows++ {
		}
		tileH := 1 + ((sbh - 1) >> log2Rows)
		rows = (sbh + tileH - 1) / tileH
	} else {
		maxArea := sbw * sbh
		widest := 0
		for sbx := 0; sbx < sbw && cols < 64; cols++ {
			widthSB := min(sbw-sbx, maxTileWidthSB)
			tileW := 1
			if widthSB > 1 {
				tileW += int(r.Uniform(uint32(widthSB)))
			}
			sbx += tileW
			widest = max(widest, tileW)
		}
		log2Cols = tileLog2(1, cols)
		if minLog2Tiles != 0 {
			maxArea >>= minLog2Tiles + 1
		}
		maxTileHeightSB := max(maxArea/widest, 1)
		for sby := 0; sby < sbh && rows < 64; rows++ {
			heightSB := min(sbh-sby, maxTileHeightSB)
			tileH := 1
			if heightSB > 1 {
				tileH += int(r.Uniform(uint32(heightSB)))
			}
			sby += tileH
		}
		log2Rows = tileLog2(1, rows)
	}
	if cols <= 0 || rows <= 0 {
		return fmt.Errorf("invalid tile grid %dx%d", cols, rows)
	}
	if log2Cols != 0 || log2Rows != 0 {
		r.Skip(log2Cols + log2Rows)
		r.Skip(2)
	}
	return r.Err()
}

func parseHeaderFilters(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader,
	refs *[8]RefFrame) error {
	yac := int(r.Bits(8))
	deltaLossless := true
	var ydc int32
	if r.Bit() != 0 {
		ydc = r.Signed(7)
		deltaLossless = deltaLossless && ydc == 0
	}
	if !seq.Monochrome {
		diffUVDC := seq.SeparateUVDeltaQ && r.Bit() != 0
		var udc, uac, vdc, vac int32
		if r.Bit() != 0 {
			udc = r.Signed(7)
			deltaLossless = deltaLossless && udc == 0
		}
		if r.Bit() != 0 {
			uac = r.Signed(7)
			deltaLossless = deltaLossless && uac == 0
		}
		if diffUVDC {
			if r.Bit() != 0 {
				vdc = r.Signed(7)
				deltaLossless = deltaLossless && vdc == 0
			}
			if r.Bit() != 0 {
				vac = r.Signed(7)
				deltaLossless = deltaLossless && vac == 0
			}
		} else {
			vdc, vac = udc, uac
		}
		_, _, _, _ = udc, uac, vdc, vac
	}
	if r.Bit() != 0 {
		r.Skip(4)
		r.Skip(4)
		if seq.SeparateUVDeltaQ {
			r.Skip(4)
		}
	}

	segEnabled := r.Bit() != 0
	var segQ [8]int16
	if segEnabled {
		updateData := true
		if hdr.PrimaryRefFrame != 7 {
			updateMap := r.Bit() != 0
			if updateMap {
				_ = r.Bit()
			}
			updateData = r.Bit() != 0
		}
		if updateData {
			for i := range segQ {
				if r.Bit() != 0 {
					segQ[i] = int16(r.Signed(9))
				}
				for range 4 {
					if r.Bit() != 0 {
						r.Skip(7)
					}
				}
				if r.Bit() != 0 {
					r.Skip(3)
				}
				_ = r.Bit()
				_ = r.Bit()
			}
		} else {
			if hdr.PrimaryRefFrame == 7 {
				return fmt.Errorf("segmentation update_data=0 without primary reference")
			}
			ref := refs[hdr.RefIdx[hdr.PrimaryRefFrame]]
			if !ref.Valid {
				return fmt.Errorf("segmentation references empty slot")
			}
			segQ = ref.SegmentQ
		}
	}

	allLossless := deltaLossless
	for i := range segQ {
		q := yac
		if segEnabled {
			q += int(segQ[i])
			q = max(0, min(255, q))
		}
		if q != 0 {
			allLossless = false
		}
	}
	if yac != 0 {
		if r.Bit() != 0 {
			r.Skip(2)
			if !hdr.AllowIntraBC {
				if r.Bit() != 0 {
					r.Skip(2)
					_ = r.Bit()
				}
			}
		}
	}
	if !allLossless && !hdr.AllowIntraBC {
		levelY0 := r.Bits(6)
		levelY1 := r.Bits(6)
		if !seq.Monochrome && (levelY0 != 0 || levelY1 != 0) {
			r.Skip(6)
			r.Skip(6)
		}
		r.Skip(3)
		if r.Bit() != 0 {
			if r.Bit() != 0 {
				for range 10 {
					if r.Bit() != 0 {
						r.Skip(7)
					}
				}
			}
		}
	}
	if !allLossless && seq.CDEF && !hdr.AllowIntraBC {
		r.Skip(2)
		nBits := int(r.Bits(2))
		for range 1 << nBits {
			r.Skip(6)
			if !seq.Monochrome {
				r.Skip(6)
			}
		}
	}
	if (!allLossless || hdr.SuperResEnabled) && seq.Restoration && !hdr.AllowIntraBC {
		types := [3]uint64{r.Bits(2), 0, 0}
		if !seq.Monochrome {
			types[1] = r.Bits(2)
			types[2] = r.Bits(2)
		}
		if types[0] != 0 || types[1] != 0 || types[2] != 0 {
			if r.Bit() != 0 && !seq.Superblock128 {
				_ = r.Bit()
			}
			if (types[1] != 0 || types[2] != 0) && seq.SubsamplingX && seq.SubsamplingY {
				_ = r.Bit()
			}
		}
	}
	if r.Err() != nil {
		return r.Err()
	}
	hdr.AllLossless = allLossless
	hdr.SegmentQ = segQ
	return nil
}

func parseHeaderTail(r *bitio.Reader, seq *SequenceHeader, hdr *FrameHeader,
	refs *[8]RefFrame) error {
	if !hdr.AllLossless {
		_ = r.Bit()
	}
	switchableCompRefs := false
	if hdr.FrameType.interOrSwitch() {
		switchableCompRefs = r.Bit() != 0
	}
	if switchableCompRefs && hdr.FrameType.interOrSwitch() && seq.OrderHint {
		if skipModeAllowed(hdr, seq, refs) {
			_ = r.Bit()
		}
	}
	if !hdr.ErrorResilient && hdr.FrameType.interOrSwitch() && seq.WarpedMotion {
		_ = r.Bit()
	}
	_ = r.Bit() // reduced_txtp_set
	for _, gmv := range refs {
		_ = gmv
	}
	if hdr.FrameType.interOrSwitch() {
		for i := range 7 {
			var motion WarpedMotion
			if r.Bit() == 0 {
				motion = defaultWarpedMotion
			} else if r.Bit() != 0 {
				motion.Type = 2
			} else if r.Bit() != 0 {
				motion.Type = 1
			} else {
				motion.Type = 3
			}
			if motion.Type != 0 {
				var refMotion WarpedMotion
				if hdr.PrimaryRefFrame == 7 {
					refMotion = defaultWarpedMotion
				} else {
					ref := refs[hdr.RefIdx[hdr.PrimaryRefFrame]]
					if !ref.Valid {
						return fmt.Errorf("global motion references empty slot")
					}
					refMotion = ref.GMV[i]
				}
				parseWarpedMotion(r, hdr, &motion, refMotion)
			}
			hdr.GMV[i] = motion
		}
	} else {
		for i := range hdr.GMV {
			hdr.GMV[i] = defaultWarpedMotion
		}
	}
	return r.Err()
}

func parseWarpedMotion(r *bitio.Reader, hdr *FrameHeader, motion *WarpedMotion,
	ref WarpedMotion) {
	bits, shift := 9-boolBit(!hdr.HP), 13+boolBit(!hdr.HP)
	if motion.Type >= 2 {
		motion.Matrix[2] = (1 << 16) + 2*r.Subexp((ref.Matrix[2]-(1<<16))>>1, 12)
		motion.Matrix[3] = 2 * r.Subexp(ref.Matrix[3]>>1, 12)
		bits, shift = 12, 10
	}
	if motion.Type == 3 {
		motion.Matrix[4] = 2 * r.Subexp(ref.Matrix[4]>>1, 12)
		motion.Matrix[5] = (1 << 16) + 2*r.Subexp((ref.Matrix[5]-(1<<16))>>1, 12)
	} else {
		motion.Matrix[4] = -motion.Matrix[3]
		motion.Matrix[5] = motion.Matrix[2]
	}
	motion.Matrix[0] = r.Subexp(ref.Matrix[0]>>shift, uint32(bits)) * (1 << shift)
	motion.Matrix[1] = r.Subexp(ref.Matrix[1]>>shift, uint32(bits)) * (1 << shift)
}

func skipModeAllowed(hdr *FrameHeader, seq *SequenceHeader, refs *[8]RefFrame) bool {
	poc := hdr.FrameOffset
	var offBefore, offAfter uint32
	hasBefore, hasAfter := false, false
	for i := range 7 {
		ref := refs[hdr.RefIdx[i]]
		if !ref.Valid {
			return false
		}
		diff := pocDiff(seq.OrderHintBits, ref.FrameOffset, poc)
		if diff > 0 {
			if !hasAfter || pocDiff(seq.OrderHintBits, offAfter, ref.FrameOffset) > 0 {
				offAfter = ref.FrameOffset
				hasAfter = true
			}
		} else if diff < 0 {
			if !hasBefore || pocDiff(seq.OrderHintBits, ref.FrameOffset, offBefore) > 0 {
				offBefore = ref.FrameOffset
				hasBefore = true
			}
		}
	}
	if hasBefore && hasAfter {
		return true
	}
	if hasBefore {
		var offBefore2 uint32
		hasBefore2 := false
		for i := range 7 {
			ref := refs[hdr.RefIdx[i]]
			if pocDiff(seq.OrderHintBits, ref.FrameOffset, offBefore) >= 0 {
				continue
			}
			if !hasBefore2 || pocDiff(seq.OrderHintBits, ref.FrameOffset, offBefore2) > 0 {
				offBefore2 = ref.FrameOffset
				hasBefore2 = true
			}
		}
		return hasBefore2
	}
	return false
}

func tileLog2(size, target int) int {
	k := 0
	for size<<k < target {
		k++
	}
	return k
}

func boolBit(v bool) int {
	if v {
		return 1
	}
	return 0
}
