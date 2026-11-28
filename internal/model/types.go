// Package model defines the input manifest describing a Blu-ray title made
// of clips (m2ts-like segments) and playlists (MPLS-like) that reference
// those clips. Real BD metadata can be converted into this manifest by an
// extractor; the analyzer only depends on the fields below.
package model

// Timestamp bases used on Blu-ray discs.
const (
	// Ticks45k is the time base of MPLS PlayItem IN/OUT time stamps:
	// 27 MHz / 600 = 45 000 ticks per second.
	Ticks45k = 45000
	// Ticks90k is the time base of PES PTS/DTS: 90 000 ticks per second.
	Ticks90k = 90000
)

// AudioStream describes one audio elementary stream inside a Clip.
type AudioStream struct {
	// PID is the transport-stream packet identifier (informational).
	PID uint16 `json:"pid"`
	// Codec is a free-form label such as "ac3", "truehd", "dts", "lpcm".
	Codec string `json:"codec"`
	// SampleRateHz is the decoded sample rate (typically 48000).
	SampleRateHz int `json:"sampleRateHz"`
	// SamplesPerFrame is the number of decoded samples produced by one
	// compressed frame. LPCM has no frame granularity and may set this to 0,
	// in which case frame checks are skipped and PrerollFrames must be 0.
	SamplesPerFrame int `json:"samplesPerFrame"`
	// PrerollFrames is how many frames before the entry frame a decoder must
	// start decoding so that the entry frame is fully primed (e.g. 1 for
	// lossy codecs, more for long-window TrueHD/DTS:X).
	PrerollFrames int `json:"prerollFrames"`
	// FirstFramePTS is the PTS of the first decodable audio frame, in 90 kHz.
	FirstFramePTS int64 `json:"firstFramePTS"`
	// LastFrameEndPTS is the PTS at which the last frame finishes decoding,
	// in 90 kHz. It equals FirstFramePTS + N*frameDuration for N frames.
	LastFrameEndPTS int64 `json:"lastFrameEndPTS"`
}

// Clip is a reusable transport-stream segment, identified by its clip id
// (the analogue of an m2ts file name / ClipInformationEntry).
type Clip struct {
	ID string `json:"id"`
	// VideoStartPTS / VideoEndPTS describe the video PTS extent (90 kHz).
	VideoStartPTS int64 `json:"videoStartPTS"`
	VideoEndPTS   int64 `json:"videoEndPTS"`
	// Audio holds every audio elementary stream carried by the clip.
	Audio []AudioStream `json:"audio"`
}

// PlayItem is one reference from a Playlist into a Clip.
//
// InTime/OutTime use the MPLS 45 kHz time base; they are converted to the
// 90 kHz audio time base during analysis.
type PlayItem struct {
	ClipID  string `json:"clipId"`
	InTime  int64  `json:"inTime45k"`
	OutTime int64  `json:"outTime45k"`
	// Seamless marks a connection condition equal to "seamless". Non-seamless
	// items are still analyzed but preroll duplication is expected to be masked
	// by the break, so it is reported at lower severity.
	Seamless bool `json:"seamless"`
}

// Playlist is an ordered list of play items, the analogue of an MPLS file.
type Playlist struct {
	ID    string     `json:"id"`
	Items []PlayItem `json:"items"`
}

// Manifest is the root input document.
type Manifest struct {
	Clips     []Clip     `json:"clips"`
	Playlists []Playlist `json:"playlists"`
}
