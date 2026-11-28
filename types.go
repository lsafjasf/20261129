package cmafswitch

import (
	"encoding/hex"
	"fmt"
)

// Resolution is a pixel width and height.
type Resolution struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

func (r Resolution) String() string {
	return fmt.Sprintf("%dx%d", r.Width, r.Height)
}

func (r Resolution) Equal(other Resolution) bool {
	return r.Width == other.Width && r.Height == other.Height
}

// CodecInfo contains the RFC 6381 codec string and the profile fields that
// matter when repointing a decoder at another CMAF representation.
type CodecInfo struct {
	SampleEntry string `json:"sampleEntry"`
	String      string `json:"string"`
	Family      string `json:"family,omitempty"`
	Profile     string `json:"profile,omitempty"`
	ProfileIDC  int    `json:"profileIdc"`
	LevelIDC    int    `json:"levelIdc"`
	ConfigHash  string `json:"configSha256,omitempty"`
}

// TrackInfo describes the single video track selected from an init fragment.
type TrackInfo struct {
	ID                uint32     `json:"id"`
	Handler           string     `json:"handler"`
	Timescale         uint32     `json:"timescale"`
	DisplayResolution Resolution `json:"displayResolution"`
	CodedResolution   Resolution `json:"codedResolution"`
	Codec             CodecInfo  `json:"codec"`
}

// InitInfo is the parsed representation-level state of a CMAF init fragment.
type InitInfo struct {
	Path             string    `json:"path,omitempty"`
	Size             int64     `json:"size"`
	SHA256           string    `json:"sha256"`
	MajorBrand       string    `json:"majorBrand,omitempty"`
	CompatibleBrands []string  `json:"compatibleBrands,omitempty"`
	Track            TrackInfo `json:"track"`
}

func hashHex(data []byte) string {
	// Kept small so callers do not have to know which hash implementation is
	// used for init identity.
	return hex.EncodeToString(sha256Sum(data))
}
