package mpls

// StreamKind classifies an STN_table entry by the menu group it feeds.
type StreamKind int

const (
	KindVideo StreamKind = iota
	KindAudio
	KindSubtitle // presentation graphics (PG)
	KindIG
	KindSecondaryAudio
	KindSecondaryVideo
	KindPiPSubtitle
	KindOther
)

func (k StreamKind) String() string {
	switch k {
	case KindVideo:
		return "video"
	case KindAudio:
		return "audio"
	case KindSubtitle:
		return "subtitle"
	case KindIG:
		return "ig"
	case KindSecondaryAudio:
		return "secondary_audio"
	case KindSecondaryVideo:
		return "secondary_video"
	case KindPiPSubtitle:
		return "pip_subtitle"
	default:
		return "other"
	}
}

// StreamEntry is the parsed StreamEntry() block of one STN_table row.
type StreamEntry struct {
	StreamType byte   // 0x01 playitem, 0x02 subpath, 0x03/0x04 pip
	PID        uint16 // ref_to_stream_PID (0 when absent)
	SubPathID  byte
	SubClipID  byte
}

// StreamAttributes is the parsed StreamAttributes() block of one row.
type StreamAttributes struct {
	CodingType  byte
	VideoFormat byte // 4 bits, video only
	FrameRate   byte // 4 bits
	AspectRatio byte // 4 bits, video only
	AudioFormat byte // 4 bits, audio only
	SampleRate  byte // 4 bits, audio only
	Language    string
	CharCode    byte // text subtitle only
}

// Stream pairs one entry with its attributes. Default marks the first
// stream of its kind inside the STN_table, i.e. the player's fallback
// selection when no PSR override exists.
type Stream struct {
	Kind    StreamKind
	Index   int // index within its kind, 0-based
	Entry   StreamEntry
	Attrs   StreamAttributes
	Default bool
}

// STNTable is one PlayItem's stream table.
type STNTable struct {
	Streams []Stream
}

// ByKind returns the streams of one kind in STN_table order.
func (t *STNTable) ByKind(kind StreamKind) []Stream {
	var out []Stream
	for _, s := range t.Streams {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

// PlayItem carries the clip reference plus its STN_table.
type PlayItem struct {
	ClipFile string // e.g. "00001"
	STCId    byte
	STN      STNTable
}

// Playlist is the parsed subset of an .mpls file.
type Playlist struct {
	Version   string
	PlayItems []PlayItem
}
