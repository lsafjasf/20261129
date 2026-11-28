package bd

// Blu-ray navigation timestamps use a 45 kHz clock.
const TicksPerSecond uint64 = 45000

type Playlist struct {
	Version      string
	PlaybackType *uint8
	PlayItems    []PlayItem
	Marks        []Mark
}

type PlayItem struct {
	Index               int
	ClipID              string
	CodecID             string
	STCID               uint8
	InTime              uint32
	OutTime             uint32
	ConnectionCondition uint8
	MultiAngle          bool
	Streams             []Stream
	Counts              StreamCounts
}

type StreamCounts struct {
	Video          uint8 `json:"video"`
	Audio          uint8 `json:"audio"`
	PG             uint8 `json:"pg"`
	IG             uint8 `json:"ig"`
	SecondaryAudio uint8 `json:"secondaryAudio"`
	SecondaryVideo uint8 `json:"secondaryVideo"`
	PIPPG          uint8 `json:"pipPg"`
	DV             uint8 `json:"dv"`
}

type Stream struct {
	Category   string `json:"category"`
	PID        uint16 `json:"pid"`
	CodingType uint8  `json:"codingType"`
	Format     uint8  `json:"format,omitempty"`
	Rate       uint8  `json:"rate,omitempty"`
	Language   string `json:"language,omitempty"`
}

type Mark struct {
	Index       int
	Type        uint8
	PlayItemRef uint16
	Time        uint32
	PID         uint16
	Duration    uint32
}

func (m Mark) IsChapter() bool {
	return m.Type == 1
}

type ClipInfo struct {
	SourcePackets uint32
	Segments      []Segment
	Streams       []ClipStream
}

type Segment struct {
	ATCIndex          int
	STCID             uint8
	PCRPID            uint16
	SPNStart          uint32
	PresentationStart uint32
	PresentationEnd   uint32
}

type ClipStream struct {
	PID        uint16
	CodingType uint8
	Language   string
}
