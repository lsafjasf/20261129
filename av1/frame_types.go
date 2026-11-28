package av1

import "fmt"

type FrameType uint8

const (
	FrameKey FrameType = iota
	FrameInter
	FrameIntra
	FrameSwitch
)

func (t FrameType) String() string {
	switch t {
	case FrameKey:
		return "KEY"
	case FrameInter:
		return "INTER"
	case FrameIntra:
		return "INTRA"
	case FrameSwitch:
		return "SWITCH"
	default:
		return fmt.Sprintf("FRAME_TYPE_%d", uint8(t))
	}
}

func (t FrameType) keyOrIntra() bool {
	return t == FrameKey || t == FrameIntra
}

func (t FrameType) interOrSwitch() bool {
	return t == FrameInter || t == FrameSwitch
}

type WarpedMotion struct {
	Type   uint8    `json:"type"`
	Matrix [6]int32 `json:"matrix"`
}

var defaultWarpedMotion = WarpedMotion{
	Type:   0,
	Matrix: [6]int32{0, 0, 1 << 16, 0, 0, 1 << 16},
}

type ScalingPoint struct {
	Value   uint8 `json:"value"`
	Scaling uint8 `json:"scaling"`
}

// FilmGrain is the parsed film_grain_params() syntax. Apply is the syntax bit
// apply_grain. A false Apply means the frame has no grain synthesis.
type FilmGrain struct {
	Apply                 bool              `json:"apply_grain"`
	Update                bool              `json:"update_grain"`
	Seed                  uint16            `json:"grain_seed"`
	RefIdx                *uint8            `json:"film_grain_params_ref_idx,omitempty"`
	NumYPoints            int               `json:"num_y_points"`
	YPoints               []ScalingPoint    `json:"point_y,omitempty"`
	ChromaScalingFromLuma bool              `json:"chroma_scaling_from_luma"`
	NumUVPoints           [2]int            `json:"num_uv_points"`
	UVPoints              [2][]ScalingPoint `json:"point_uv,omitempty"`
	ScalingShift          int               `json:"scaling_shift"`
	ARCoeffLag            int               `json:"ar_coeff_lag"`
	ARCoeffsY             []int16           `json:"ar_coeffs_y,omitempty"`
	ARCoeffsUV            [2][]int16        `json:"ar_coeffs_uv,omitempty"`
	ARCoeffShift          int               `json:"ar_coeff_shift"`
	GrainScaleShift       int               `json:"grain_scale_shift"`
	UVMult                [2]int16          `json:"uv_mult"`
	UVLumaMult            [2]int16          `json:"uv_luma_mult"`
	UVOffset              [2]int16          `json:"uv_offset"`
	Overlap               bool              `json:"overlap_flag"`
	ClipToRestrictedRange bool              `json:"clip_to_restricted_range"`
}

func (g *FilmGrain) clone() *FilmGrain {
	if g == nil {
		return nil
	}
	out := *g
	out.YPoints = append([]ScalingPoint(nil), g.YPoints...)
	for i := range out.UVPoints {
		out.UVPoints[i] = append([]ScalingPoint(nil), g.UVPoints[i]...)
		out.ARCoeffsUV[i] = append([]int16(nil), g.ARCoeffsUV[i]...)
	}
	out.ARCoeffsY = append([]int16(nil), g.ARCoeffsY...)
	if g.RefIdx != nil {
		v := *g.RefIdx
		out.RefIdx = &v
	}
	return &out
}

type FrameHeader struct {
	Index                   int             `json:"index"`
	SampleIndex             int             `json:"sample_index"`
	OBUIndex                int             `json:"obu_index"`
	OBUType                 OBUType         `json:"obu_type"`
	TemporalID              uint8           `json:"temporal_id"`
	SpatialID               uint8           `json:"spatial_id"`
	ShowExistingFrame       bool            `json:"show_existing_frame"`
	ExistingFrameIdx        int             `json:"existing_frame_idx,omitempty"`
	FrameType               FrameType       `json:"frame_type"`
	ShowFrame               bool            `json:"show_frame"`
	ShowableFrame           bool            `json:"showable_frame"`
	ErrorResilient          bool            `json:"error_resilient_mode"`
	DisableCDFUpdate        bool            `json:"disable_cdf_update"`
	RefreshContext          bool            `json:"refresh_frame_context"`
	FrameID                 uint32          `json:"frame_id,omitempty"`
	FrameOffset             uint32          `json:"order_hint,omitempty"`
	PrimaryRefFrame         int             `json:"primary_ref_frame"`
	RefreshFrameFlags       uint8           `json:"refresh_frame_flags"`
	RefIdx                  [7]uint8        `json:"ref_frame_idx"`
	FrameSizeOverride       bool            `json:"frame_size_override"`
	AllowScreenContentTools uint8           `json:"allow_screen_content_tools"`
	ForceIntegerMV          uint8           `json:"force_integer_mv"`
	AllowIntraBC            bool            `json:"allow_intrabc"`
	AllLossless             bool            `json:"all_lossless"`
	SegmentQ                [8]int16        `json:"-"`
	GMV                     [7]WarpedMotion `json:"-"`
	Width                   int             `json:"width"`
	Height                  int             `json:"height"`
	RenderWidth             int             `json:"render_width"`
	RenderHeight            int             `json:"render_height"`
	SuperResEnabled         bool            `json:"superres_enabled"`
	HP                      bool            `json:"allow_high_precision_mv"`
	FilmGrain               *FilmGrain      `json:"film_grain,omitempty"`

	GrainSignaled    bool `json:"grain_signaled"`
	GrainInherited   bool `json:"grain_inherited"`
	GrainRefSlot     *int `json:"grain_ref_slot,omitempty"`
	GrainSourceFrame *int `json:"grain_source_frame,omitempty"`
	GrainBitsStart   int  `json:"grain_bits_start,omitempty"`
	GrainBitsEnd     int  `json:"grain_bits_end,omitempty"`
	HeaderBits       int  `json:"header_bits"`
	HeaderBytes      int  `json:"header_bytes"`
	TrailingBits     int  `json:"trailing_bits,omitempty"`
	OBUPayloadBytes  int  `json:"obu_payload_bytes,omitempty"`
	TileBytes        int  `json:"tile_bytes,omitempty"`
	OBU              *OBU `json:"-"`

	codedWidth int
}

func (f *FrameHeader) Displayed() bool {
	return f.ShowExistingFrame || f.ShowFrame
}

type RefFrame struct {
	Valid        bool
	Index        int
	FrameType    FrameType
	FrameOffset  uint32
	Width        int
	Height       int
	RenderWidth  int
	RenderHeight int
	FilmGrain    *FilmGrain
	GMV          [7]WarpedMotion
	SegmentQ     [8]int16
}
