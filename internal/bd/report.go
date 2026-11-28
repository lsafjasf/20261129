package bd

type Report struct {
	Source    string           `json:"source"`
	Playlists []PlaylistReport `json:"playlists"`
	Findings  []Finding        `json:"findings"`
	Summary   Summary          `json:"summary"`
}

type PlaylistReport struct {
	Path         string           `json:"path"`
	Version      string           `json:"version"`
	PlaybackType *uint8           `json:"playbackType,omitempty"`
	Duration     uint64           `json:"durationTicks"`
	DurationText string           `json:"duration"`
	PlayItems    []PlayItemReport `json:"playItems"`
	Marks        []MarkReport     `json:"marks"`
	Chapters     []ChapterReport  `json:"chapters"`
	Findings     []Finding        `json:"-"`
}

type PlayItemReport struct {
	Index               int          `json:"index"`
	ClipID              string       `json:"clipId"`
	CodecID             string       `json:"codecId"`
	STCID               uint8        `json:"stcId"`
	InTime              uint32       `json:"inTimeTicks"`
	OutTime             uint32       `json:"outTimeTicks"`
	In                  string       `json:"in"`
	Out                 string       `json:"out"`
	Duration            uint64       `json:"durationTicks"`
	DurationText        string       `json:"duration"`
	ConnectionCondition uint8        `json:"connectionCondition"`
	MultiAngle          bool         `json:"multiAngle,omitempty"`
	Segment             *SegmentInfo `json:"segment,omitempty"`
	Streams             []Stream     `json:"streams,omitempty"`
	Counts              StreamCounts `json:"streamCounts"`
	Playable            bool         `json:"playable"`
}

type SegmentInfo struct {
	STCID             uint8  `json:"stcId"`
	PCRPID            uint16 `json:"pcrPid"`
	SPNStart          uint32 `json:"spnStart"`
	PresentationStart uint32 `json:"presentationStartTicks"`
	PresentationEnd   uint32 `json:"presentationEndTicks"`
	Start             string `json:"start"`
	End               string `json:"end"`
}

type MarkReport struct {
	Index       int    `json:"index"`
	Type        uint8  `json:"type"`
	Chapter     bool   `json:"chapter"`
	PlayItemRef int    `json:"playItemRef"`
	Time        uint32 `json:"timeTicks"`
	TimeText    string `json:"time"`
	Timeline    uint64 `json:"timelineTicks,omitempty"`
	TimelineOK  bool   `json:"timelinePositionValid"`
	Status      string `json:"status"`
}

type ChapterReport struct {
	Number       int    `json:"number"`
	Mark         int    `json:"mark"`
	PlayItemRef  int    `json:"playItemRef"`
	TimeTicks    uint32 `json:"timeTicks"`
	Time         string `json:"time"`
	Timeline     uint64 `json:"timelineTicks"`
	TimelineText string `json:"timeline"`
	Status       string `json:"status"`
}

type Finding struct {
	Severity string  `json:"severity"`
	Code     string  `json:"code"`
	Playlist string  `json:"playlist,omitempty"`
	PlayItem *int    `json:"playItem,omitempty"`
	Mark     *int    `json:"mark,omitempty"`
	ClipID   string  `json:"clipId,omitempty"`
	Ticks    *uint32 `json:"ticks,omitempty"`
	Message  string  `json:"message"`
}

type Summary struct {
	Playlists int `json:"playlists"`
	PlayItems int `json:"playItems"`
	Marks     int `json:"marks"`
	Chapters  int `json:"chapters"`
	Errors    int `json:"errors"`
	Warnings  int `json:"warnings"`
}

func (r *Report) finalize() {
	r.Summary = Summary{}
	for i := range r.Playlists {
		pl := &r.Playlists[i]
		r.Summary.Playlists++
		r.Summary.PlayItems += len(pl.PlayItems)
		r.Summary.Marks += len(pl.Marks)
		r.Summary.Chapters += len(pl.Chapters)
	}
	for _, finding := range r.Findings {
		switch finding.Severity {
		case "error":
			r.Summary.Errors++
		case "warning":
			r.Summary.Warnings++
		}
	}
}

func intRef(v int) *int {
	return &v
}

func ticksRef(v uint32) *uint32 {
	return &v
}
