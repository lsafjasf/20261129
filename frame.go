package av1prefix

import "fmt"

const (
	frameTypeKey       = 0
	frameTypeInter     = 1
	frameTypeIntraOnly = 2
	frameTypeSwitch    = 3

	primaryRefNone = 7
	numRefFrames   = 8
	refsPerFrame   = 7
)

type referenceFrame struct {
	Valid         bool
	FrameID       string
	OBUID         string
	Width         int
	Height        int
	UpscaledWidth int
	RenderWidth   int
	RenderHeight  int
	FrameType     uint8
	OrderHint     uint64
}

type tileLayout struct {
	Cols          int
	Rows          int
	ColsLog2      int
	RowsLog2      int
	TileSizeBytes int
}

type frameHeaderInfo struct {
	ShowExisting             bool
	ShowableFrame            bool
	FrameToShow              int
	FrameType                uint8
	ShowFrame                bool
	KeyFrame                 bool
	ErrorResilient           bool
	DisableCDFUpdate         bool
	DisableFrameEndUpdateCDF bool
	AllowScreenContentTools  bool
	AllowIntrabc             bool
	ForceIntegerMV           bool
	AllowHighPrecisionMV     bool
	UseRefFrameMVS           bool
	PrimaryRefFrame          int
	Width                    int
	Height                   int
	UpscaledWidth            int
	RenderWidth              int
	RenderHeight             int
	OrderHint                uint64
	RefreshFlags             uint8
	RefSlots                 []int
	Tiles                    tileLayout
	HeaderBits               int
	HeaderBytes              int
}

func parseFrameHeader(payload []byte, seq *sequenceInfo, refs *[numRefFrames]referenceFrame, temporalID, spatialID uint8) (*frameHeaderInfo, error) {
	if err := seq.validate(); err != nil {
		return nil, err
	}
	r := newBitReader(payload)
	h := &frameHeaderInfo{RefSlots: []int{}}
	allFrames := uint8((1 << numRefFrames) - 1)
	frameIsIntra := false

	if seq.ReducedStillPictureHeader {
		h.FrameType = frameTypeKey
		h.ShowFrame = true
		h.ShowableFrame = false
		h.KeyFrame = true
		frameIsIntra = true
	} else {
		showExisting, err := r.bit()
		if err != nil {
			return nil, err
		}
		if showExisting == 1 {
			idx, err := r.read(3)
			if err != nil {
				return nil, err
			}
			h.ShowExisting = true
			h.FrameToShow = int(idx)
			if seq.DecoderModelInfoPresent && !seq.EqualPictureInterval {
				if err = r.skip(seq.FramePresentationTimeLength); err != nil {
					return nil, err
				}
			}
			if seq.FrameIDNumbersPresent {
				if err = r.skip(seq.FrameIDLength); err != nil {
					return nil, err
				}
			}
			if refs[idx].Valid {
				h.FrameType = refs[idx].FrameType
				h.Width = refs[idx].Width
				h.Height = refs[idx].Height
				h.UpscaledWidth = refs[idx].UpscaledWidth
				h.RenderWidth = refs[idx].RenderWidth
				h.RenderHeight = refs[idx].RenderHeight
			}
			h.HeaderBits = r.pos
			h.HeaderBytes = r.bytesRead()
			return h, nil
		}

		frameType, err := r.read(2)
		if err != nil {
			return nil, err
		}
		h.FrameType = uint8(frameType)
		h.KeyFrame = h.FrameType == frameTypeKey
		frameIsIntra = h.FrameType == frameTypeKey || h.FrameType == frameTypeIntraOnly
		showFrame, err := r.bit()
		if err != nil {
			return nil, err
		}
		h.ShowFrame = showFrame == 1
		if h.ShowFrame && seq.DecoderModelInfoPresent && !seq.EqualPictureInterval {
			if err = r.skip(seq.FramePresentationTimeLength); err != nil {
				return nil, err
			}
		}
		if !h.ShowFrame {
			showable, err := r.bit()
			if err != nil {
				return nil, err
			}
			h.ShowableFrame = showable == 1
		} else {
			h.ShowableFrame = h.FrameType != frameTypeKey
		}
	}

	errorResilient := h.FrameType == frameTypeSwitch || (h.KeyFrame && h.ShowFrame)
	if !errorResilient {
		value, err := r.bit()
		if err != nil {
			return nil, err
		}
		errorResilient = value == 1
	}
	h.ErrorResilient = errorResilient

	disableCDF, err := r.bit()
	if err != nil {
		return nil, err
	}
	h.DisableCDFUpdate = disableCDF == 1
	allowScreenContentTools := seq.SeqForceScreenContentTools == 1
	if seq.SeqForceScreenContentTools == selectScreenContentTools {
		value, err := r.bit()
		if err != nil {
			return nil, err
		}
		allowScreenContentTools = value == 1
	}
	forceIntegerMV := seq.SeqForceIntegerMV == 1
	if allowScreenContentTools && seq.SeqForceIntegerMV == selectIntegerMV {
		value, err := r.bit()
		if err != nil {
			return nil, err
		}
		forceIntegerMV = value == 1
	}
	if frameIsIntra {
		forceIntegerMV = true
	}
	h.AllowScreenContentTools = allowScreenContentTools
	h.ForceIntegerMV = forceIntegerMV
	if seq.FrameIDNumbersPresent {
		if err = r.skip(seq.FrameIDLength); err != nil { // current_frame_id
			return nil, err
		}
	}

	frameSizeOverride := false
	if h.FrameType == frameTypeSwitch {
		frameSizeOverride = true
	} else if !seq.ReducedStillPictureHeader {
		value, err := r.bit()
		if err != nil {
			return nil, err
		}
		frameSizeOverride = value == 1
	}
	orderHint, err := r.read(seq.OrderHintBits)
	if err != nil {
		return nil, err
	}
	h.OrderHint = orderHint

	h.PrimaryRefFrame = primaryRefNone
	if !frameIsIntra && !errorResilient {
		primaryRef, err := r.read(3)
		if err != nil {
			return nil, err
		}
		h.PrimaryRefFrame = int(primaryRef)
	}
	if seq.DecoderModelInfoPresent {
		present, err := r.bit()
		if err != nil {
			return nil, err
		}
		if present == 1 {
			for op := 0; op < seq.OperatingPointCount; op++ {
				if !seq.DecoderModelPresent[op] {
					continue
				}
				idc := seq.OperatingPointIDC[op]
				inTemporal := (idc >> temporalID) & 1
				inSpatial := (idc >> (spatialID + 8)) & 1
				if idc == 0 || (inTemporal == 1 && inSpatial == 1) {
					if err = r.skip(seq.BufferRemovalTimeLength); err != nil {
						return nil, err
					}
				}
			}
		}
	}

	if h.FrameType == frameTypeSwitch || (h.KeyFrame && h.ShowFrame) {
		h.RefreshFlags = allFrames
	} else {
		flags, err := r.read(8)
		if err != nil {
			return nil, err
		}
		h.RefreshFlags = uint8(flags)
	}
	if (!frameIsIntra || h.RefreshFlags != allFrames) && errorResilient && seq.EnableOrderHint {
		if err = r.skip(numRefFrames * seq.OrderHintBits); err != nil {
			return nil, err
		}
	}

	if frameIsIntra {
		if err = parseFrameSize(r, seq, h, frameSizeOverride); err != nil {
			return nil, err
		}
		if err = parseRenderSize(r, h); err != nil {
			return nil, err
		}
		if allowScreenContentTools && h.UpscaledWidth == h.Width {
			allowIntrabc, err := r.bit()
			if err != nil {
				return nil, err
			}
			h.AllowIntrabc = allowIntrabc == 1
		}
	} else {
		shortSignaling := false
		if seq.EnableOrderHint {
			value, err := r.bit()
			if err != nil {
				return nil, err
			}
			shortSignaling = value == 1
			if shortSignaling {
				last, err := r.read(3)
				if err != nil {
					return nil, err
				}
				gold, err := r.read(3)
				if err != nil {
					return nil, err
				}
				h.RefSlots = deriveShortRefs(seq, refs, h.OrderHint, int(last), int(gold))
			}
		}
		var refIdx [refsPerFrame]int
		if shortSignaling {
			copy(refIdx[:], h.RefSlots)
		} else {
			for i := 0; i < refsPerFrame; i++ {
				idx, err := r.read(3)
				if err != nil {
					return nil, err
				}
				refIdx[i] = int(idx)
				h.RefSlots = append(h.RefSlots, int(idx))
				if seq.FrameIDNumbersPresent {
					if err = r.skip(seq.DeltaFrameIDLength); err != nil {
						return nil, err
					}
				}
			}
		}
		if frameSizeOverride && !errorResilient {
			if err = parseFrameSizeWithRefs(r, seq, h, refs, &refIdx); err != nil {
				return nil, err
			}
		} else {
			if err = parseFrameSize(r, seq, h, frameSizeOverride); err != nil {
				return nil, err
			}
			if err = parseRenderSize(r, h); err != nil {
				return nil, err
			}
		}
		if !forceIntegerMV {
			highPrecision, err := r.bit()
			if err != nil {
				return nil, err
			}
			h.AllowHighPrecisionMV = highPrecision == 1
		}
		switchable, err := r.bit()
		if err != nil {
			return nil, err
		}
		if switchable == 0 {
			if err = r.skip(2); err != nil { // interpolation_filter
				return nil, err
			}
		}
		if _, err = r.bit(); err != nil { // is_motion_mode_switchable
			return nil, err
		}
		if !errorResilient && seq.EnableRefFrameMVS {
			useRefMVS, err := r.bit()
			if err != nil {
				return nil, err
			}
			h.UseRefFrameMVS = useRefMVS == 1
		}
	}

	if !seq.ReducedStillPictureHeader && disableCDF == 0 {
		disableEnd, err := r.bit()
		if err != nil {
			return nil, err
		}
		h.DisableFrameEndUpdateCDF = disableEnd == 1
	} else {
		h.DisableFrameEndUpdateCDF = true
	}
	layout, err := parseTileInfo(r, seq, h.Width, h.Height)
	if err != nil {
		return nil, err
	}
	h.Tiles = layout
	if err = parseFrameHeaderTail(r, seq, h, refs, frameIsIntra); err != nil {
		return nil, err
	}
	h.HeaderBits = r.pos
	h.HeaderBytes = r.bytesRead()
	return h, nil
}

func parseFrameSize(r *bitReader, seq *sequenceInfo, h *frameHeaderInfo, override bool) error {
	if override {
		widthMinus1, err := r.read(seq.FrameWidthBits)
		if err != nil {
			return err
		}
		heightMinus1, err := r.read(seq.FrameHeightBits)
		if err != nil {
			return err
		}
		h.Width = int(widthMinus1) + 1
		h.Height = int(heightMinus1) + 1
	} else {
		h.Width = seq.MaxFrameWidth
		h.Height = seq.MaxFrameHeight
	}
	return parseSuperres(r, seq, h)
}

func parseRenderSize(r *bitReader, h *frameHeaderInfo) error {
	different, err := r.bit()
	if err != nil {
		return err
	}
	if different == 1 {
		width, err := r.read(16)
		if err != nil {
			return err
		}
		height, err := r.read(16)
		if err != nil {
			return err
		}
		h.RenderWidth = int(width) + 1
		h.RenderHeight = int(height) + 1
	} else {
		h.RenderWidth = h.UpscaledWidth
		h.RenderHeight = h.Height
	}
	return nil
}

func parseSuperres(r *bitReader, seq *sequenceInfo, h *frameHeaderInfo) error {
	useSuperres := false
	if seq.EnableSuperres {
		value, err := r.bit()
		if err != nil {
			return err
		}
		useSuperres = value == 1
	}
	if useSuperres {
		denomMinus9, err := r.read(3)
		if err != nil {
			return err
		}
		h.UpscaledWidth = h.Width
		denom := int(denomMinus9) + 9
		h.Width = (h.UpscaledWidth*8 + denom/2) / denom
	} else {
		h.UpscaledWidth = h.Width
	}
	return nil
}

func parseFrameSizeWithRefs(r *bitReader, seq *sequenceInfo, h *frameHeaderInfo, refs *[numRefFrames]referenceFrame, refIdx *[refsPerFrame]int) error {
	found := false
	for i := 0; i < refsPerFrame; i++ {
		value, err := r.bit()
		if err != nil {
			return err
		}
		if value == 0 {
			continue
		}
		if refIdx[i] < 0 || refIdx[i] >= len(refs) {
			return fmt.Errorf("frame_size_with_refs refers to invalid slot %d", refIdx[i])
		}
		ref := refs[refIdx[i]]
		if !ref.Valid {
			return fmt.Errorf("frame_size_with_refs refers to invalid reference slot %d", refIdx[i])
		}
		h.Width = ref.UpscaledWidth
		h.Height = ref.Height
		h.UpscaledWidth = ref.UpscaledWidth
		h.RenderWidth = ref.RenderWidth
		h.RenderHeight = ref.RenderHeight
		found = true
		break
	}
	if !found {
		if err := parseFrameSize(r, seq, h, true); err != nil {
			return err
		}
		return parseRenderSize(r, h)
	}
	return parseSuperres(r, seq, h)
}
