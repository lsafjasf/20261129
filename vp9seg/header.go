package vp9seg

import "errors"

// Frame type constants.
const (
	FrameTypeKey   = 0
	FrameTypeInter = 1
)

// Color spaces (VP9 spec 6.2.2).
const (
	ColorSpaceUnknown  = 0
	ColorSpaceBT601    = 1
	ColorSpaceBT709    = 2
	ColorSpaceSMPTE170 = 3
	ColorSpaceSMPTE240 = 4
	ColorSpaceBT2020   = 5
	ColorSpaceReserved = 6
	ColorSpaceSRGB     = 7
)

// RefFrame describes a reference frame buffer slot.
type RefFrame struct {
	Width, Height int
	Valid         bool
}

// FrameHeader is the parsed VP9 uncompressed frame header, up to and
// including the segmentation params, tile info and compressed header size.
type FrameHeader struct {
	Profile int

	ShowExistingFrame bool
	FrameToShowMapIdx int

	FrameType      int
	ShowFrame      bool
	ErrorResilient bool
	IntraOnly      bool

	ResetFrameContext int
	RefreshFrameFlags uint8
	RefFrameIdx       [3]int
	RefFrameSignBias  [3]bool

	AllowHighPrecisionMV   bool
	InterpFilterSwitchable bool
	RawInterpFilter        int

	RefreshFrameContext bool
	FrameParallelMode   bool
	FrameContextIdx     int

	LoopFilterLevel     int
	LoopFilterSharpness int
	LFDeltaEnabled      bool
	LFRefDeltas         [4]int
	LFModeDeltas        [2]int

	BaseQIdx   int
	DeltaQYDC  int
	DeltaQUVDC int
	DeltaQUVAC int

	Width, Height             int
	RenderWidth, RenderHeight int

	BitDepth     int
	ColorSpace   int
	ColorRange   bool
	SubsamplingX bool
	SubsamplingY bool

	TileColsLog2 int
	TileRowsLog2 int

	CompressedHeaderSize int

	// HeaderSize is the uncompressed header length in bytes.
	HeaderSize int
}

// Keyframe reports whether this is a keyframe.
func (h *FrameHeader) Keyframe() bool { return h.FrameType == FrameTypeKey }

// FrameIsIntra reports whether the frame uses only intra prediction
// (keyframe or intra-only frame).
func (h *FrameHeader) FrameIsIntra() bool { return h.Keyframe() || h.IntraOnly }

// MiCols/MiRows return the frame dimensions in 8x8 mode-info units, the
// granularity of the segmentation map.
func (h *FrameHeader) MiCols() int { return (h.Width + 7) >> 3 }
func (h *FrameHeader) MiRows() int { return (h.Height + 7) >> 3 }

// ParseFrameHeader parses the VP9 uncompressed frame header from data.
// refs holds the decoder's eight reference frame buffer slots and is needed
// to resolve frame_size_with_refs for inter frames; it may be nil when
// parsing a keyframe or when reference sizes are irrelevant to the caller.
// If seg is non-nil, the segmentation params are parsed into it, updating
// its persistent cross-frame state in place; if seg is nil the segmentation
// params (and everything after them) are skipped.
func ParseFrameHeader(data []byte, refs *[8]RefFrame, seg *Segmentation) (*FrameHeader, error) {
	r := newBitReader(data)
	h := &FrameHeader{}
	if err := h.parse(r, refs, seg); err != nil {
		return nil, err
	}
	h.HeaderSize = r.ByteOffset()
	return h, nil
}

func (h *FrameHeader) parse(r *bitReader, refs *[8]RefFrame, seg *Segmentation) error {
	marker, err := r.Bits(2)
	if err != nil {
		return err
	}
	if marker != 2 {
		return errors.New("vp9seg: invalid frame marker")
	}
	low, err := r.Bit()
	if err != nil {
		return err
	}
	high, err := r.Bit()
	if err != nil {
		return err
	}
	h.Profile = high<<1 | low
	if h.Profile == 3 {
		if _, err := r.Bits(1); err != nil { // reserved_zero
			return err
		}
	}
	showExisting, err := r.Bit()
	if err != nil {
		return err
	}
	h.ShowExistingFrame = showExisting != 0
	if h.ShowExistingFrame {
		idx, err := r.Bits(3)
		if err != nil {
			return err
		}
		h.FrameToShowMapIdx = int(idx)
		return nil
	}
	ft, err := r.Bit()
	if err != nil {
		return err
	}
	h.FrameType = ft
	sf, err := r.Bit()
	if err != nil {
		return err
	}
	h.ShowFrame = sf != 0
	er, err := r.Bit()
	if err != nil {
		return err
	}
	h.ErrorResilient = er != 0

	if h.Keyframe() {
		if err := h.parseSyncCode(r); err != nil {
			return err
		}
		if err := h.parseColorConfig(r); err != nil {
			return err
		}
		if err := h.parseFrameSize(r); err != nil {
			return err
		}
		if err := h.parseRenderSize(r); err != nil {
			return err
		}
		h.RefreshFrameFlags = 0xFF
	} else if err := h.parseInter(r, refs); err != nil {
		return err
	}

	if !h.ErrorResilient {
		rfc, err := r.Bit()
		if err != nil {
			return err
		}
		h.RefreshFrameContext = rfc != 0
		fpm, err := r.Bit()
		if err != nil {
			return err
		}
		h.FrameParallelMode = fpm != 0
	}
	fcIdx, err := r.Bits(2)
	if err != nil {
		return err
	}
	h.FrameContextIdx = int(fcIdx)
	if err := h.parseLoopFilter(r); err != nil {
		return err
	}
	if err := h.parseQuantization(r); err != nil {
		return err
	}
	if seg != nil {
		// Keyframes, intra-only frames and error-resilient frames reset
		// the persistent segmentation state before new params are applied
		// (setup_past_independence), so stale features or labels from an
		// unrelated reference picture can never leak into this frame.
		if h.Keyframe() || h.IntraOnly || h.ErrorResilient {
			seg.ResetPastIndependence()
		}
		if err := seg.parseParams(r); err != nil {
			return err
		}
		if err := h.parseTileInfo(r); err != nil {
			return err
		}
		sz, err := r.Bits(16)
		if err != nil {
			return err
		}
		h.CompressedHeaderSize = int(sz)
	}
	return nil
}
