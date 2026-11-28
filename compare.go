package cmafswitch

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	ReasonTrackMismatch         = "TRACK_MISMATCH"
	ReasonCodecMismatch         = "CODEC_MISMATCH"
	ReasonProfileMismatch       = "CODEC_PROFILE_MISMATCH"
	ReasonLevelMismatch         = "CODEC_LEVEL_MISMATCH"
	ReasonCodecConfigMismatch   = "CODEC_CONFIG_MISMATCH"
	ReasonTimescaleMismatch     = "TIMESCALE_MISMATCH"
	ReasonResolutionMismatch    = "RESOLUTION_MISMATCH"
	ReasonInitMismatch          = "INIT_FRAGMENT_MISMATCH"
	ReasonInitReused            = "INIT_FRAGMENT_REUSED"
	ReasonDeclarationMismatch   = "INIT_DECLARATION_MISMATCH"
	ReasonTrackIDDeclaration    = "TRACK_ID_DECLARATION_MISMATCH"
	ReasonHandlerDeclaration    = "TRACK_HANDLER_DECLARATION_MISMATCH"
	ReasonCodecDeclaration      = "CODEC_DECLARATION_MISMATCH"
	ReasonTimescaleDeclaration  = "TIMESCALE_DECLARATION_MISMATCH"
	ReasonResolutionDeclaration = "RESOLUTION_DECLARATION_MISMATCH"
)

// Difference is one minimal field-level difference between two
// representations. Fields are only emitted when their values differ.
type Difference struct {
	Field  string `json:"field"`
	A      string `json:"a"`
	B      string `json:"b"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Rejection is a machine-readable reason that the pair cannot switch
// seamlessly, or that a representation's declaration does not match its init.
type Rejection struct {
	Code   string `json:"code"`
	Field  string `json:"field,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// RepresentationResult captures declared-versus-init checks for one
// representation.
type RepresentationResult struct {
	ID          string       `json:"id"`
	InitPath    string       `json:"initPath"`
	Expect      Expectations `json:"expectations,omitempty"`
	Init        InitInfo     `json:"init"`
	Valid       bool         `json:"valid"`
	Differences []Difference `json:"differences,omitempty"`
	Rejections  []Rejection  `json:"rejections,omitempty"`
}

// PairResult is the pairwise seamless-switch verdict.
type PairResult struct {
	A           string       `json:"a"`
	B           string       `json:"b"`
	Compatible  bool         `json:"compatible"`
	Differences []Difference `json:"differences,omitempty"`
	Rejections  []Rejection  `json:"rejections,omitempty"`
}

// Report is the complete switching-set analysis.
type Report struct {
	SwitchingSet    string                 `json:"switchingSet,omitempty"`
	Valid           bool                   `json:"valid"`
	Representations []RepresentationResult `json:"representations"`
	Pairs           []PairResult           `json:"pairs"`
}

func (r Representation) effectiveTrack() TrackInfo {
	track := r.Init.Track
	if r.Expect.TrackID != nil {
		track.ID = *r.Expect.TrackID
	}
	if r.Expect.Handler != "" {
		track.Handler = r.Expect.Handler
	}
	if r.Expect.Timescale != nil {
		track.Timescale = *r.Expect.Timescale
	}
	if r.Expect.Resolution != nil {
		track.DisplayResolution = *r.Expect.Resolution
	}
	if r.Expect.Codec != "" {
		track.Codec = effectiveCodec(track.Codec, r.Expect.Codec)
	}
	return track
}

func effectiveCodec(parsed CodecInfo, declared string) CodecInfo {
	out := parsed
	out.String = declared
	parts := strings.SplitN(declared, ".", 2)
	if len(parts) != 2 {
		return out
	}
	format := strings.ToLower(parts[0])
	fields := strings.Split(parts[1], ".")
	switch format {
	case "avc1", "avc3":
		applyAVCString(&out, fields[0])
	case "hvc1", "hev1":
		applyHEVCString(&out, fields)
	case "vp09":
		applyVP9String(&out, fields)
	case "av01":
		applyAV1String(&out, fields)
	}
	return out
}

func applyAVCString(out *CodecInfo, value string) {
	if len(value) < 6 {
		return
	}
	profile, err1 := strconv.ParseUint(value[0:2], 16, 8)
	_, err2 := strconv.ParseUint(value[2:4], 16, 8)
	level, err3 := strconv.ParseUint(value[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return
	}
	out.ProfileIDC = int(profile)
	out.LevelIDC = int(level)
	out.Profile = avcProfileName(int(profile))
}

func applyHEVCString(out *CodecInfo, fields []string) {
	if len(fields) < 3 {
		return
	}
	profileField := fields[0]
	if len(profileField) > 1 && (profileField[0] == 'A' || profileField[0] == 'B' || profileField[0] == 'C') {
		profileField = profileField[1:]
	}
	profile, err := strconv.Atoi(profileField)
	if err != nil {
		return
	}
	levelField := fields[2]
	if len(levelField) > 1 && (levelField[0] == 'L' || levelField[0] == 'H') {
		levelField = levelField[1:]
	}
	level, err := strconv.Atoi(levelField)
	if err != nil {
		return
	}
	out.ProfileIDC = profile
	out.LevelIDC = level
	out.Profile = hevcProfileName(profile)
}

func applyVP9String(out *CodecInfo, fields []string) {
	if len(fields) < 2 {
		return
	}
	profile, err1 := strconv.Atoi(fields[0])
	level, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil {
		return
	}
	out.ProfileIDC = profile
	out.LevelIDC = level
	out.Profile = fmt.Sprintf("Profile %d", profile)
}

func applyAV1String(out *CodecInfo, fields []string) {
	if len(fields) < 2 {
		return
	}
	profile, err := strconv.Atoi(fields[0])
	if err != nil {
		return
	}
	levelField := fields[1]
	if len(levelField) > 1 && (levelField[len(levelField)-1] == 'M' || levelField[len(levelField)-1] == 'H') {
		levelField = levelField[:len(levelField)-1]
	}
	level, err := strconv.Atoi(levelField)
	if err != nil {
		return
	}
	out.ProfileIDC = profile
	out.LevelIDC = level
	out.Profile = av1ProfileName(profile)
}

func codecFamily(codec CodecInfo) string {
	if codec.Family != "" {
		return strings.ToLower(codec.Family)
	}
	if i := strings.IndexByte(codec.String, '.'); i > 0 {
		return strings.ToLower(codec.String[:i])
	}
	return strings.ToLower(codec.String)
}

func codecDisplay(codec CodecInfo) string {
	if codec.Profile != "" {
		return fmt.Sprintf("%s (%s)", codec.String, codec.Profile)
	}
	return codec.String
}

func sameCodecString(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func comparePair(a, b Representation) PairResult {
	result := PairResult{A: a.ID, B: b.ID}
	trackA, trackB := a.effectiveTrack(), b.effectiveTrack()

	if trackA.Handler != trackB.Handler {
		result.add(Difference{
			Field: "track.handler", A: trackA.Handler, B: trackB.Handler,
			Reason: ReasonTrackMismatch, Detail: "track handler type must match",
		})
	}
	if trackA.ID != trackB.ID {
		result.add(Difference{
			Field: "track.id", A: strconv.FormatUint(uint64(trackA.ID), 10),
			B: strconv.FormatUint(uint64(trackB.ID), 10), Reason: ReasonTrackMismatch,
			Detail: "track_ID is part of the cached moov/traf decoder state",
		})
	}
	compareCodec(&result, trackA.Codec, trackB.Codec)
	if trackA.Timescale != trackB.Timescale {
		result.add(Difference{
			Field: "timescale", A: strconv.FormatUint(uint64(trackA.Timescale), 10),
			B: strconv.FormatUint(uint64(trackB.Timescale), 10), Reason: ReasonTimescaleMismatch,
			Detail: "media timescales differ; sample timestamps need remapping",
		})
	}
	compareResolution(&result, trackA, trackB)
	compareInit(&result, a, b)

	if a.Init.SHA256 == b.Init.SHA256 && len(result.Differences) > 0 {
		result.addRejection(Rejection{
			Code: ReasonInitReused, Field: "initFragment",
			Detail: "the same init fragment is used by representations with different effective parameters",
		})
	}
	result.Compatible = len(result.Rejections) == 0
	return result
}

func (r *PairResult) add(diff Difference) {
	r.Differences = append(r.Differences, diff)
	r.addRejection(Rejection{Code: diff.Reason, Field: diff.Field, Detail: diff.Detail})
}

func (r *PairResult) addRejection(rejection Rejection) {
	for _, existing := range r.Rejections {
		if existing.Code == rejection.Code && existing.Field == rejection.Field {
			return
		}
	}
	r.Rejections = append(r.Rejections, rejection)
}
