package cmafswitch

import (
	"fmt"
	"strconv"
	"strings"
)

func compareCodec(result *PairResult, a, b CodecInfo) {
	if codecFamily(a) != codecFamily(b) {
		result.add(Difference{
			Field: "codec", A: codecDisplay(a), B: codecDisplay(b),
			Reason: ReasonCodecMismatch, Detail: "sample entry/codec family differs",
		})
		return
	}
	if a.ProfileIDC != b.ProfileIDC {
		result.add(Difference{
			Field: "codec.profile", A: codecDisplay(a), B: codecDisplay(b),
			Reason: ReasonProfileMismatch, Detail: "encoding profile differs",
		})
		return
	}
	if a.LevelIDC != b.LevelIDC {
		result.add(Difference{
			Field: "codec.level", A: codecDisplay(a), B: codecDisplay(b),
			Reason: ReasonLevelMismatch, Detail: "codec level differs",
		})
		return
	}
	if !sameCodecString(a.String, b.String) {
		result.add(Difference{
			Field: "codec.string", A: codecDisplay(a), B: codecDisplay(b),
			Reason: ReasonCodecConfigMismatch, Detail: "codec parameter string differs",
		})
		return
	}
	if a.ConfigHash != "" && b.ConfigHash != "" && a.ConfigHash != b.ConfigHash {
		result.add(Difference{
			Field: "codec.configSha256", A: shortHash(a.ConfigHash), B: shortHash(b.ConfigHash),
			Reason: ReasonCodecConfigMismatch, Detail: "codec configuration bytes differ",
		})
	}
}

func compareResolution(result *PairResult, a, b TrackInfo) {
	if !a.DisplayResolution.Equal(b.DisplayResolution) {
		result.add(Difference{
			Field: "resolution", A: a.DisplayResolution.String(), B: b.DisplayResolution.String(),
			Reason: ReasonResolutionMismatch, Detail: "display resolution differs",
		})
		return
	}
	if !a.CodedResolution.Equal(b.CodedResolution) {
		result.add(Difference{
			Field: "codedResolution", A: a.CodedResolution.String(), B: b.CodedResolution.String(),
			Reason: ReasonResolutionMismatch, Detail: "coded sample resolution differs",
		})
	}
}

func compareInit(result *PairResult, a, b Representation) {
	if a.Init.SHA256 == b.Init.SHA256 {
		return
	}
	result.add(Difference{
		Field: "initFragment.sha256", A: shortHash(a.Init.SHA256), B: shortHash(b.Init.SHA256),
		Reason: ReasonInitMismatch,
		Detail: initByteDetail(a.rawBytes(), b.rawBytes()),
	})
}

func shortHash(hash string) string {
	if len(hash) <= 16 {
		return hash
	}
	return hash[:16]
}

func initByteDetail(a, b []byte) string {
	common := len(a)
	if len(b) < common {
		common = len(b)
	}
	first := -1
	for i := 0; i < common; i++ {
		if a[i] != b[i] {
			first = i
			break
		}
	}
	if first < 0 && len(a) == len(b) {
		return "init bytes are identical"
	}
	if first < 0 {
		first = common
	}
	last := first
	changed := 0
	for i := 0; i < common; i++ {
		if a[i] != b[i] {
			last = i
			changed++
		}
	}
	if len(a) != len(b) {
		longer := len(a)
		if len(b) > longer {
			longer = len(b)
		}
		last = longer - 1
		changed += longer - common
	}
	return fmt.Sprintf("first differing byte at offset %d, last at %d, %d bytes differ (init lengths %d/%d)",
		first, last, changed, len(a), len(b))
}

func checkRepresentation(r Representation) RepresentationResult {
	result := RepresentationResult{
		ID: r.ID, InitPath: r.InitPath, Expect: r.Expect, Init: r.Init, Valid: true,
	}
	track := r.Init.Track
	if r.Expect.TrackID != nil && *r.Expect.TrackID != track.ID {
		result.add(Difference{
			Field:  "declared.track.id",
			A:      strconv.FormatUint(uint64(*r.Expect.TrackID), 10),
			B:      strconv.FormatUint(uint64(track.ID), 10),
			Reason: ReasonTrackIDDeclaration,
			Detail: "declared track id does not match tkhd in the reused init fragment",
		})
	}
	if r.Expect.Handler != "" && r.Expect.Handler != track.Handler {
		result.add(Difference{
			Field: "declared.track.handler", A: r.Expect.Handler, B: track.Handler,
			Reason: ReasonHandlerDeclaration,
			Detail: "declared track handler does not match hdlr",
		})
	}
	if r.Expect.Timescale != nil && *r.Expect.Timescale != track.Timescale {
		result.add(Difference{
			Field:  "declared.timescale",
			A:      strconv.FormatUint(uint64(*r.Expect.Timescale), 10),
			B:      strconv.FormatUint(uint64(track.Timescale), 10),
			Reason: ReasonTimescaleDeclaration,
			Detail: "declared timescale does not match mdhd",
		})
	}
	if r.Expect.Resolution != nil {
		want := *r.Expect.Resolution
		if !want.Equal(track.DisplayResolution) && !want.Equal(track.CodedResolution) {
			result.add(Difference{
				Field: "declared.resolution", A: want.String(), B: track.DisplayResolution.String(),
				Reason: ReasonResolutionDeclaration,
				Detail: "declared resolution does not match tkhd or the sample entry",
			})
		}
	}
	if r.Expect.Codec != "" && !declaredCodecMatches(r.Expect.Codec, track.Codec) {
		result.add(Difference{
			Field: "declared.codec", A: r.Expect.Codec, B: codecDisplay(track.Codec),
			Reason: ReasonCodecDeclaration,
			Detail: "declared codec/profile does not match the sample entry or codec configuration box",
		})
	}
	return result
}

func (r *RepresentationResult) add(diff Difference) {
	r.Valid = false
	r.Differences = append(r.Differences, diff)
	r.Rejections = append(r.Rejections, Rejection{
		Code: diff.Reason, Field: diff.Field, Detail: diff.Detail,
	})
}

func declaredCodecMatches(declared string, parsed CodecInfo) bool {
	declared = strings.ToLower(strings.TrimSpace(declared))
	parsedString := strings.ToLower(strings.TrimSpace(parsed.String))
	if declared == parsedString {
		return true
	}
	if len(declared) == 4 {
		return codecFamily(parsed) == declared
	}
	return false
}
