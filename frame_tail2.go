package av1prefix

func deriveShortRefs(seq *sequenceInfo, refs *[numRefFrames]referenceFrame, currentHint uint64, lastSlot, goldSlot int) []int {
	const (
		lastRef   = 0
		last2Ref  = 1
		last3Ref  = 2
		bwdRef    = 3
		altRef2   = 4
		goldenRef = 5
		altRef    = 6
	)
	indices := []int{-1, -1, -1, -1, -1, -1, -1}
	if lastSlot >= 0 && lastSlot < len(refs) {
		indices[lastRef] = lastSlot
	}
	if goldSlot >= 0 && goldSlot < len(refs) {
		indices[goldenRef] = goldSlot
	}
	var used [numRefFrames]bool
	if lastSlot >= 0 && lastSlot < len(refs) {
		used[lastSlot] = true
	}
	if goldSlot >= 0 && goldSlot < len(refs) {
		used[goldSlot] = true
	}
	curHint := 1 << (seq.OrderHintBits - 1)
	var shifted [numRefFrames]int
	for i := range refs {
		shifted[i] = curHint + relativeDistance(refs[i].OrderHint, currentHint, seq.OrderHintBits)
	}
	findBackward := func(latest bool) int {
		ref := -1
		best := 0
		for i := 0; i < len(refs); i++ {
			hint := shifted[i]
			if used[i] || hint < curHint {
				continue
			}
			if ref < 0 || latest && hint >= best || !latest && hint < best {
				ref = i
				best = hint
			}
		}
		return ref
	}
	if ref := findBackward(true); ref >= 0 {
		indices[altRef] = ref
		used[ref] = true
	}
	if ref := findBackward(false); ref >= 0 {
		indices[bwdRef] = ref
		used[ref] = true
	}
	if ref := findBackward(false); ref >= 0 {
		indices[altRef2] = ref
		used[ref] = true
	}
	forwardRefs := []int{last2Ref, last3Ref, bwdRef, altRef2, altRef}
	for _, refFrame := range forwardRefs {
		if indices[refFrame] >= 0 {
			continue
		}
		ref := -1
		best := 0
		for i := 0; i < len(refs); i++ {
			hint := shifted[i]
			if used[i] || hint >= curHint {
				continue
			}
			if ref < 0 || hint >= best {
				ref = i
				best = hint
			}
		}
		if ref >= 0 {
			indices[refFrame] = ref
			used[ref] = true
		}
	}
	ref := -1
	best := 0
	for i := 0; i < len(refs); i++ {
		if !used[i] && (ref < 0 || shifted[i] < best) {
			ref = i
			best = shifted[i]
		}
	}
	for i := range indices {
		if indices[i] < 0 {
			indices[i] = ref
		}
	}
	return indices
}

func skipModeAllowed(seq *sequenceInfo, h *frameHeaderInfo, refs *[numRefFrames]referenceFrame, frameIsIntra, referenceSelect bool) bool {
	if frameIsIntra || !referenceSelect || !seq.EnableOrderHint || len(h.RefSlots) < refsPerFrame {
		return false
	}
	forwardIdx, backwardIdx := -1, -1
	var forwardHint, backwardHint uint64
	for i := 0; i < refsPerFrame; i++ {
		slot := h.RefSlots[i]
		if slot < 0 || slot >= len(refs) || !refs[slot].Valid {
			continue
		}
		refHint := refs[slot].OrderHint
		dist := relativeDistance(refHint, h.OrderHint, seq.OrderHintBits)
		if dist < 0 {
			if forwardIdx < 0 || relativeDistance(refHint, forwardHint, seq.OrderHintBits) > 0 {
				forwardIdx = i
				forwardHint = refHint
			}
		} else if dist > 0 {
			if backwardIdx < 0 || relativeDistance(refHint, backwardHint, seq.OrderHintBits) < 0 {
				backwardIdx = i
				backwardHint = refHint
			}
		}
	}
	if forwardIdx < 0 {
		return false
	}
	if backwardIdx >= 0 {
		return true
	}
	secondForwardIdx := -1
	var secondForwardHint uint64
	for i := 0; i < refsPerFrame; i++ {
		slot := h.RefSlots[i]
		if slot < 0 || slot >= len(refs) || !refs[slot].Valid {
			continue
		}
		refHint := refs[slot].OrderHint
		if relativeDistance(refHint, forwardHint, seq.OrderHintBits) < 0 {
			if secondForwardIdx < 0 || relativeDistance(refHint, secondForwardHint, seq.OrderHintBits) > 0 {
				secondForwardIdx = i
				secondForwardHint = refHint
			}
		}
	}
	return secondForwardIdx >= 0
}

func relativeDistance(a, b uint64, bits int) int {
	if bits <= 0 {
		return 0
	}
	diff := int(a - b)
	mask := 1 << (bits - 1)
	return (diff & (mask - 1)) - (diff & mask)
}

func parseGlobalMotion(r *bitReader, h *frameHeaderInfo, frameIsIntra bool) error {
	if frameIsIntra {
		return nil
	}
	for ref := 0; ref < refsPerFrame; ref++ {
		isGlobal, err := r.bit()
		if err != nil {
			return err
		}
		model := 0
		if isGlobal == 1 {
			rotZoom, err := r.bit()
			if err != nil {
				return err
			}
			if rotZoom == 1 {
				model = 2
			} else {
				translation, err := r.bit()
				if err != nil {
					return err
				}
				if translation == 1 {
					model = 1
				} else {
					model = 3
				}
			}
		}
		if model >= 2 {
			if err := consumeGlobalParam(r, model, 2, h.AllowHighPrecisionMV); err != nil {
				return err
			}
			if err := consumeGlobalParam(r, model, 3, h.AllowHighPrecisionMV); err != nil {
				return err
			}
			if model == 3 {
				if err := consumeGlobalParam(r, model, 4, h.AllowHighPrecisionMV); err != nil {
					return err
				}
				if err := consumeGlobalParam(r, model, 5, h.AllowHighPrecisionMV); err != nil {
					return err
				}
			}
		}
		if model >= 1 {
			if err := consumeGlobalParam(r, model, 0, h.AllowHighPrecisionMV); err != nil {
				return err
			}
			if err := consumeGlobalParam(r, model, 1, h.AllowHighPrecisionMV); err != nil {
				return err
			}
		}
	}
	return nil
}

func consumeGlobalParam(r *bitReader, model, index int, allowHighPrecision bool) error {
	absBits := 12
	if index < 2 {
		if model == 1 {
			absBits = 9
			if !allowHighPrecision {
				absBits--
			}
		}
	}
	numSyms := 2*(1<<absBits) + 1
	return consumeSubexp(r, numSyms)
}

func consumeSubexp(r *bitReader, numSyms int) error {
	i, mk, k := 0, 0, 3
	for {
		b2 := k
		if i > 0 {
			b2 = k + i - 1
		}
		a := 1 << b2
		if numSyms <= mk+3*a {
			_, err := r.ns(numSyms - mk)
			return err
		}
		more, err := r.bit()
		if err != nil {
			return err
		}
		if more == 1 {
			i++
			mk += a
		} else {
			return r.skip(b2)
		}
	}
}

func parseFilmGrain(r *bitReader, seq *sequenceInfo, h *frameHeaderInfo) error {
	if !seq.FilmGrainParamsPresent || (!h.ShowFrame && !h.ShowableFrame) {
		return nil
	}
	apply, err := r.bit()
	if err != nil || apply == 0 {
		return err
	}
	if err = r.skip(16); err != nil { // grain_seed
		return err
	}
	update := true
	if h.FrameType == frameTypeInter {
		update, err = readBitBool(r)
		if err != nil {
			return err
		}
	}
	if !update {
		return r.skip(3) // film_grain_params_ref_idx
	}

	numY, err := r.read(4)
	if err != nil {
		return err
	}
	if err = r.skip(int(numY) * 16); err != nil {
		return err
	}
	chromaFromLuma := false
	if !seq.Monochrome {
		chromaFromLuma, err = readBitBool(r)
		if err != nil {
			return err
		}
	}
	numCb, numCr := uint64(0), uint64(0)
	if !seq.Monochrome && !chromaFromLuma && !(seq.SubsamplingX && seq.SubsamplingY && numY == 0) {
		if numCb, err = r.read(4); err != nil {
			return err
		}
		if err = r.skip(int(numCb) * 16); err != nil {
			return err
		}
		if numCr, err = r.read(4); err != nil {
			return err
		}
		if err = r.skip(int(numCr) * 16); err != nil {
			return err
		}
	}
	if err = r.skip(4); err != nil { // scaling and AR lag
		return err
	}
	lag, err := r.read(2)
	if err != nil {
		return err
	}
	numPosLuma := 2 * int(lag) * (int(lag) + 1)
	numPosChroma := numPosLuma
	if numY > 0 {
		numPosChroma++
		if err = r.skip(numPosLuma * 8); err != nil {
			return err
		}
	}
	if !seq.Monochrome && (chromaFromLuma || numCb > 0) {
		if err = r.skip(numPosChroma * 8); err != nil {
			return err
		}
	}
	if !seq.Monochrome && (chromaFromLuma || numCr > 0) {
		if err = r.skip(numPosChroma * 8); err != nil {
			return err
		}
	}
	if err = r.skip(4); err != nil { // ar_coeff_shift and grain_scale_shift
		return err
	}
	if numCb > 0 {
		if err = r.skip(8 + 8 + 9); err != nil {
			return err
		}
	}
	if numCr > 0 {
		if err = r.skip(8 + 8 + 9); err != nil {
			return err
		}
	}
	return r.skip(2) // overlap_flag, clip_to_restricted_range
}
