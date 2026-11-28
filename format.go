package dnxprobe

import (
	"errors"
	"fmt"
)

// ChromaSampling is the horizontal/vertical chroma sampling of the coded
// picture. DNxHR can signal 4:2:2, 4:2:0, and 4:4:4.
type ChromaSampling string

const (
	Chroma422 ChromaSampling = "4:2:2"
	Chroma420 ChromaSampling = "4:2:0"
	Chroma444 ChromaSampling = "4:4:4"
)

func (c ChromaSampling) Valid() bool {
	return c == Chroma422 || c == Chroma420 || c == Chroma444
}

// ColorModel distinguishes YCbCr from the RGB coding mode used by DNxHR 444.
type ColorModel string

const (
	ColorYCbCr ColorModel = "YCbCr"
	ColorRGB   ColorModel = "RGB"
)

// AlphaCompression describes how an optional alpha plane is coded.
type AlphaCompression string

const (
	AlphaNone AlphaCompression = "none"
	AlphaDCT  AlphaCompression = "DCT"
	AlphaRLE  AlphaCompression = "RLE"
)

// StreamInfo is the verified format of one VC-3 coding unit. It is populated
// only after every available bitstream and container claim agrees.
type StreamInfo struct {
	Container            ContainerInfo    `json:"container"`
	Profile              string           `json:"profile"`
	CID                  uint32           `json:"compression_id"`
	Width                int              `json:"width"`
	Height               int              `json:"height"`
	BitDepth             int              `json:"bit_depth"`
	ChromaSampling       ChromaSampling   `json:"chroma_sampling"`
	ColorModel           ColorModel       `json:"color_model"`
	Alpha                bool             `json:"alpha"`
	AlphaCompression     AlphaCompression `json:"alpha_compression"`
	PreMultipliedAlpha   bool             `json:"premultiplied_alpha"`
	Interlaced           bool             `json:"interlaced"`
	FieldEncoded         bool             `json:"field_encoded"`
	MaxCompressedFrame   uint64           `json:"max_compressed_frame_bytes"`
	Resource             ResourceEstimate `json:"resource"`
	InspectedFrameOffset int64            `json:"inspected_frame_offset"`
	InspectedFrameSize   uint64           `json:"inspected_frame_size"`
	Warnings             []string         `json:"warnings,omitempty"`
}

// ContainerInfo records what the wrapper independently asserted. Pointer
// fields are nil when the wrapper does not carry trustworthy information.
type ContainerInfo struct {
	Kind             string  `json:"kind"`
	CodecTag         string  `json:"codec_tag,omitempty"`
	Width            *int    `json:"width,omitempty"`
	Height           *int    `json:"height,omitempty"`
	BitDepth         *int    `json:"bit_depth,omitempty"`
	ChromaSampling   string  `json:"chroma_sampling,omitempty"`
	Alpha            *bool   `json:"alpha,omitempty"`
	CID              *uint32 `json:"compression_id,omitempty"`
	SampleOffset     int64   `json:"sample_offset,omitempty"`
	SampleSize       uint64  `json:"sample_size,omitempty"`
	NominalPixelSize int     `json:"nominal_pixel_size,omitempty"`
}

// InconsistencyError means two independent sources made incompatible claims.
// Callers should preserve the error instead of selecting a preferred value.
type InconsistencyError struct {
	Field     string
	Bitstream string
	Container string
	Detail    string
}

func (e *InconsistencyError) Error() string {
	msg := fmt.Sprintf("inconsistent %s: bitstream=%s container=%s", e.Field, e.Bitstream, e.Container)
	if e.Detail != "" {
		msg += " (" + e.Detail + ")"
	}
	return msg
}

// UnsupportedError reports a wrapper or a coding mode that this package will
// not guess about.
type UnsupportedError struct {
	Feature string
}

func (e *UnsupportedError) Error() string {
	return "unsupported " + e.Feature
}

func inconsistency(field, bitstream, container, detail string) error {
	return &InconsistencyError{
		Field: field, Bitstream: bitstream, Container: container, Detail: detail,
	}
}

func ptr[T any](v T) *T { return &v }

func bitRateLabel(cid uint32) string {
	switch cid {
	case 1235:
		return "DNxHD 145/175/185/365/440"
	case 1237:
		return "DNxHD 115/120/145/240/290"
	case 1238:
		return "DNxHD 175/185/220/365/440"
	case 1241:
		return "DNxHD 185/220"
	case 1242:
		return "DNxHD 120/145"
	case 1243:
		return "DNxHD 185/220"
	case 1244:
		return "DNxHD 120/145"
	case 1250:
		return "DNxHD 90/180/220"
	case 1251:
		return "DNxHD 90/110/180/220"
	case 1252:
		return "DNxHD 60/75/120/145"
	case 1253:
		return "DNxHD 36/45/75/90"
	case 1256:
		return "DNxHD 444"
	case 1258:
		return "DNxHD 42/60/75/115"
	case 1259:
		return "DNxHD 63/84/100/110"
	case 1260:
		return "DNxHD 80/90/100/110"
	default:
		return "DNxHD"
	}
}

func profileForCID(cid uint32) string {
	switch cid {
	case 1270:
		return "DNxHR 444"
	case 1271:
		return "DNxHR HQX"
	case 1272:
		return "DNxHR HQ"
	case 1273:
		return "DNxHR SQ"
	case 1274:
		return "DNxHR LB"
	default:
		return bitRateLabel(cid)
	}
}

func isDNxHRCID(cid uint32) bool {
	return cid >= 1270 && cid <= 1274
}

func knownCID(cid uint32) bool {
	switch cid {
	case 1235, 1237, 1238, 1241, 1242, 1243, 1244, 1250, 1251, 1252,
		1253, 1256, 1258, 1259, 1260, 1270, 1271, 1272, 1273, 1274:
		return true
	default:
		return false
	}
}

func profileCheck(cid uint32, depth int, chroma ChromaSampling, alpha, lla bool) error {
	if !knownCID(cid) {
		return &UnsupportedError{Feature: fmt.Sprintf("compression ID %d", cid)}
	}

	allowedDepths := map[int]bool{}
	allowedChroma := map[ChromaSampling]bool{}
	alphaAllowed := false

	switch cid {
	case 1270:
		allowedDepths[10], allowedDepths[12] = true, true
		allowedChroma[Chroma444] = true
		alphaAllowed = true
	case 1271:
		allowedDepths[10], allowedDepths[12] = true, true
		allowedChroma[Chroma422] = true
		alphaAllowed = true
	case 1272, 1273:
		allowedDepths[8] = true
		allowedChroma[Chroma422], allowedChroma[Chroma420] = true, true
		alphaAllowed = true
	case 1274:
		allowedDepths[8] = true
		allowedChroma[Chroma422], allowedChroma[Chroma420] = true, true
	case 1256:
		allowedDepths[10] = true
		allowedChroma[Chroma444] = true
	case 1235, 1241, 1250:
		allowedDepths[10] = true
		allowedChroma[Chroma422] = true
	default:
		allowedDepths[8] = true
		allowedChroma[Chroma422] = true
	}

	if !allowedDepths[depth] {
		return fmt.Errorf("CID %d does not permit %d-bit samples", cid, depth)
	}
	if !allowedChroma[chroma] {
		return fmt.Errorf("CID %d does not permit %s sampling", cid, chroma)
	}
	if alpha && !alphaAllowed {
		return fmt.Errorf("CID %d does not permit alpha", cid)
	}
	if lla && (cid != 1270 || !alpha) {
		return fmt.Errorf("lossless alpha is only valid with alpha-enabled CID 1270")
	}
	return nil
}

func expectedHVN(cid uint32) int {
	if isDNxHRCID(cid) {
		return 3
	}
	if cid == 1256 || cid == 1258 || cid == 1259 || cid == 1260 {
		return 2
	}
	return 1
}

var (
	ErrNotDNx       = errors.New("not a VC-3/DNx bitstream")
	ErrTruncated    = errors.New("truncated VC-3/DNx data")
	ErrNoVideoTrack = errors.New("container has no DNx video track")
)
