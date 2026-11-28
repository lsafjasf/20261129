package av1prefix

var segmentationFeatureBits = [8]int{8, 6, 6, 6, 6, 3, 0, 0}
var segmentationFeatureSigned = [8]bool{true, true, true, true, true, false, false, false}
var segmentationFeatureMax = [8]int{255, 63, 63, 63, 63, 7, 0, 0}

func parseFrameHeaderTail(r *bitReader, seq *sequenceInfo, h *frameHeaderInfo, refs *[numRefFrames]referenceFrame, frameIsIntra bool) error {
	baseQ, err := r.read(8)
	if err != nil {
		return err
	}
	deltaQ := [4]int{}
	if deltaQ[0], err = readDeltaQ(r); err != nil {
		return err
	}
	if seq.NumPlanes > 1 {
		diffUV := false
		if seq.SeparateUVDQ {
			value, err := r.bit()
			if err != nil {
				return err
			}
			diffUV = value == 1
		}
		if deltaQ[1], err = readDeltaQ(r); err != nil {
			return err
		}
		if deltaQ[2], err = readDeltaQ(r); err != nil {
			return err
		}
		if diffUV {
			if deltaQ[3], err = readDeltaQ(r); err != nil {
				return err
			}
		}
	}
	usingQMatrix, err := r.bit()
	if err != nil {
		return err
	}
	if usingQMatrix == 1 {
		if err = r.skip(8); err != nil { // qm_y and qm_u
			return err
		}
		if seq.SeparateUVDQ {
			if err = r.skip(4); err != nil { // qm_v
				return err
			}
		}
	}

	featureData, err := parseSegmentation(r, h.PrimaryRefFrame)
	if err != nil {
		return err
	}
	codedLossless := true
	for segment := 0; segment < 8; segment++ {
		qindex := int(baseQ)
		if featureData[segment][0] != 0 {
			qindex += featureData[segment][0]
			if qindex < 0 {
				qindex = 0
			} else if qindex > 255 {
				qindex = 255
			}
		}
		if qindex != 0 || deltaQ[0] != 0 || deltaQ[1] != 0 || deltaQ[2] != 0 || deltaQ[3] != 0 {
			codedLossless = false
		}
	}
	allLossless := codedLossless && h.Width == h.UpscaledWidth

	deltaQPresent := false
	if baseQ > 0 {
		value, err := r.bit()
		if err != nil {
			return err
		}
		deltaQPresent = value == 1
	}
	if deltaQPresent {
		if err = r.skip(2); err != nil { // delta_q_res
			return err
		}
		if !h.AllowIntrabc {
			present, err := r.bit()
			if err != nil {
				return err
			}
			if present == 1 {
				if err = r.skip(3); err != nil { // res and multi
					return err
				}
			}
		}
	}

	if !codedLossless && !h.AllowIntrabc {
		if err = parseLoopFilter(r, seq.NumPlanes); err != nil {
			return err
		}
	}
	if !codedLossless && !h.AllowIntrabc && seq.EnableCDEF {
		if err = parseCDEF(r, seq.NumPlanes); err != nil {
			return err
		}
	}
	if !allLossless && !h.AllowIntrabc && seq.EnableRestoration {
		if err = parseRestoration(r, seq); err != nil {
			return err
		}
	}
	if !codedLossless {
		if _, err = r.bit(); err != nil { // tx_mode_select
			return err
		}
	}

	referenceSelect := false
	if !frameIsIntra {
		value, err := r.bit()
		if err != nil {
			return err
		}
		referenceSelect = value == 1
	}
	skipAllowed := skipModeAllowed(seq, h, refs, frameIsIntra, referenceSelect)
	if skipAllowed {
		if _, err = r.bit(); err != nil { // skip_mode_present
			return err
		}
	}
	if !frameIsIntra && !h.ErrorResilient && seq.EnableWarpedMotion {
		if _, err = r.bit(); err != nil { // allow_warped_motion
			return err
		}
	}
	if _, err = r.bit(); err != nil { // reduced_tx_set
		return err
	}
	if err = parseGlobalMotion(r, h, frameIsIntra); err != nil {
		return err
	}
	return parseFilmGrain(r, seq, h)
}

func readDeltaQ(r *bitReader) (int, error) {
	present, err := r.bit()
	if err != nil || present == 0 {
		return 0, err
	}
	value, err := r.read(7)
	if err != nil {
		return 0, err
	}
	return signExtend(int(value), 7), nil
}

func parseSegmentation(r *bitReader, primaryRefFrame int) ([8][8]int, error) {
	var data [8][8]int
	enabled, err := r.bit()
	if err != nil || enabled == 0 {
		return data, err
	}
	updateMap := true
	updateData := true
	if primaryRefFrame != primaryRefNone {
		if updateMap, err = readBitBool(r); err != nil {
			return data, err
		}
		if updateMap {
			if _, err = r.bit(); err != nil { // segmentation_temporal_update
				return data, err
			}
		}
		if updateData, err = readBitBool(r); err != nil {
			return data, err
		}
	}
	if !updateData {
		return data, nil
	}
	for segment := 0; segment < 8; segment++ {
		for feature := 0; feature < 8; feature++ {
			active, err := r.bit()
			if err != nil {
				return data, err
			}
			if active == 0 {
				continue
			}
			bits := segmentationFeatureBits[feature]
			if bits == 0 {
				continue
			}
			value, err := r.read(bits)
			if err != nil {
				return data, err
			}
			n := int(value)
			if segmentationFeatureSigned[feature] {
				n = signExtend(n, bits)
			}
			if n < -segmentationFeatureMax[feature] {
				n = -segmentationFeatureMax[feature]
			} else if n > segmentationFeatureMax[feature] {
				n = segmentationFeatureMax[feature]
			}
			data[segment][feature] = n
		}
	}
	return data, nil
}

func parseLoopFilter(r *bitReader, planes int) error {
	level0, err := r.read(6)
	if err != nil {
		return err
	}
	level1, err := r.read(6)
	if err != nil {
		return err
	}
	if planes > 1 && (level0 != 0 || level1 != 0) {
		if err = r.skip(12); err != nil { // chroma levels
			return err
		}
	}
	if err = r.skip(3); err != nil { // sharpness
		return err
	}
	deltaEnabled, err := r.bit()
	if err != nil || deltaEnabled == 0 {
		return err
	}
	update, err := r.bit()
	if err != nil || update == 0 {
		return err
	}
	for i := 0; i < 8; i++ {
		active, err := r.bit()
		if err != nil {
			return err
		}
		if active == 1 {
			if err = r.skip(7); err != nil {
				return err
			}
		}
	}
	for i := 0; i < 2; i++ {
		active, err := r.bit()
		if err != nil {
			return err
		}
		if active == 1 {
			if err = r.skip(7); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseCDEF(r *bitReader, planes int) error {
	if err := r.skip(2); err != nil { // cdef_damping_minus_3
		return err
	}
	bits, err := r.read(2)
	if err != nil {
		return err
	}
	for i := 0; i < 1<<bits; i++ {
		if err = r.skip(6); err != nil { // y strength
			return err
		}
		if planes > 1 {
			if err = r.skip(6); err != nil { // uv strength
				return err
			}
		}
	}
	return nil
}

func parseRestoration(r *bitReader, seq *sequenceInfo) error {
	usesLR := false
	usesChromaLR := false
	for plane := 0; plane < seq.NumPlanes; plane++ {
		lrType, err := r.read(2)
		if err != nil {
			return err
		}
		if lrType != 0 {
			usesLR = true
			if plane > 0 {
				usesChromaLR = true
			}
		}
	}
	if !usesLR {
		return nil
	}
	if seq.Use128x128Superblock {
		if err := r.skip(1); err != nil { // lr_unit_shift
			return err
		}
	} else {
		shift, err := r.bit()
		if err != nil {
			return err
		}
		if shift == 1 {
			if err = r.skip(1); err != nil { // lr_unit_extra_shift
				return err
			}
		}
	}
	if seq.SubsamplingX && seq.SubsamplingY && usesChromaLR {
		if err := r.skip(1); err != nil { // lr_uv_shift
			return err
		}
	}
	return nil
}

func readBitBool(r *bitReader) (bool, error) {
	value, err := r.bit()
	return value == 1, err
}

func signExtend(value, bits int) int {
	sign := 1 << (bits - 1)
	if value&sign != 0 {
		return value - (1 << bits)
	}
	return value
}
