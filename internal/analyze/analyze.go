// Package analyze implements seamless-branch switch checks for Blu-ray style
// playlists that share clip segments. It detects switches whose audio preroll
// handling leads to duplicated or truncated audio.
package analyze

import (
	"fmt"
	"sort"

	"bluraybranch/internal/model"
)

// Analyzer holds validated manifest data and derived indexes.
type Analyzer struct {
	manifest model.Manifest
	clips    map[string]*model.Clip
	timing   map[string][]frameTiming // per clip, per audio stream
	findings []Finding
}

// New validates the manifest and builds clip/stream indexes.
func New(m model.Manifest) (*Analyzer, error) {
	a := &Analyzer{
		manifest: m,
		clips:    make(map[string]*model.Clip),
		timing:   make(map[string][]frameTiming),
	}
	if err := a.validate(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Analyzer) validate() error {
	if len(a.manifest.Clips) == 0 {
		return fmt.Errorf("manifest contains no clips")
	}
	if len(a.manifest.Playlists) == 0 {
		return fmt.Errorf("manifest contains no playlists")
	}
	seenClip := make(map[string]bool)
	for i := range a.manifest.Clips {
		c := &a.manifest.Clips[i]
		if c.ID == "" {
			return fmt.Errorf("clip at index %d has no id", i)
		}
		if seenClip[c.ID] {
			return fmt.Errorf("duplicate clip id %q", c.ID)
		}
		seenClip[c.ID] = true
		if c.VideoEndPTS < c.VideoStartPTS {
			return fmt.Errorf("clip %q: video end PTS before start PTS", c.ID)
		}
		timings := make([]frameTiming, 0, len(c.Audio))
		for _, s := range c.Audio {
			ft, err := newFrameTiming(s)
			if err != nil {
				return fmt.Errorf("clip %q: %w", c.ID, err)
			}
			if ft.framed() && (s.FirstFramePTS < c.VideoStartPTS || s.LastFrameEndPTS > c.VideoEndPTS) {
				return fmt.Errorf("clip %q stream pid %d: audio extent [%d,%d) outside video [%d,%d)",
					c.ID, s.PID, s.FirstFramePTS, s.LastFrameEndPTS, c.VideoStartPTS, c.VideoEndPTS)
			}
			timings = append(timings, ft)
		}
		a.clips[c.ID] = c
		a.timing[c.ID] = timings
	}
	seenPL := make(map[string]bool)
	for _, pl := range a.manifest.Playlists {
		if pl.ID == "" {
			return fmt.Errorf("playlist has no id")
		}
		if seenPL[pl.ID] {
			return fmt.Errorf("duplicate playlist id %q", pl.ID)
		}
		seenPL[pl.ID] = true
		if len(pl.Items) == 0 {
			return fmt.Errorf("playlist %q has no play items", pl.ID)
		}
		for i, it := range pl.Items {
			if _, ok := a.clips[it.ClipID]; !ok {
				return fmt.Errorf("playlist %q item %d: unknown clip %q", pl.ID, i, it.ClipID)
			}
			if it.OutTime < it.InTime {
				return fmt.Errorf("playlist %q item %d: out time before in time", pl.ID, i)
			}
			if it.InTime < 0 || it.OutTime < 0 {
				return fmt.Errorf("playlist %q item %d: negative time stamp", pl.ID, i)
			}
		}
	}
	return nil
}

// entry is the fully resolved geometry of one play item's IN point, per
// audio stream.
type entry struct {
	playlistID string
	itemIndex  int
	clipID     string
	seamless   bool
	// inPTS/outPTS are the MPLS 45 kHz IN/OUT times mapped to 90 kHz.
	inPTS  int64
	outPTS int64
	// per-stream results, aligned with clip.Audio.
	streams []entryStream
}

type entryStream struct {
	pid              uint16
	frameDuration    int64
	framed           bool
	frameIndex       int64 // index of the frame containing the IN point
	alignedStart     int64 // frame boundary at or before inPTS
	subFrameResidual int64 // inPTS - alignedStart
	prerollStart     int64 // PTS where decoding must begin
	prerollFrames    int
	firstFramePTS    int64
	lastFrameEndPTS  int64
	clipStartEntry   bool // alignedStart is the clip's first audio frame
}

// resolveEntry converts a play item into 90 kHz entry geometry.
func (a *Analyzer) resolveEntry(pl model.Playlist, idx int) entry {
	it := pl.Items[idx]
	e := entry{
		playlistID: pl.ID,
		itemIndex:  idx,
		clipID:     it.ClipID,
		seamless:   it.Seamless,
		inPTS:      it.InTime * 2,
		outPTS:     it.OutTime * 2,
	}
	for _, ft := range a.timing[it.ClipID] {
		es := entryStream{
			pid:             ft.stream.PID,
			framed:          ft.framed(),
			frameDuration:   ft.frameDuration,
			firstFramePTS:   ft.stream.FirstFramePTS,
			lastFrameEndPTS: ft.stream.LastFrameEndPTS,
			prerollFrames:   ft.stream.PrerollFrames,
		}
		if ft.framed() {
			es.alignedStart = ft.alignedStartPTS(e.inPTS)
			es.frameIndex = ft.frameIndex(e.inPTS)
			es.subFrameResidual = e.inPTS - es.alignedStart
			es.prerollStart = es.alignedStart - ft.prerollDuration()
			es.clipStartEntry = es.alignedStart == ft.stream.FirstFramePTS
		} else {
			es.alignedStart = e.inPTS
			es.prerollStart = e.inPTS
		}
		e.streams = append(e.streams, es)
	}
	return e
}

// Analyze runs every check and returns deterministic, sorted findings.
func (a *Analyzer) Analyze() []Finding {
	a.findings = nil
	entries := a.buildEntries()
	a.checkSegmentReuse(entries)
	for _, e := range entries {
		a.checkEntryBounds(e)
	}
	a.checkSharedClipSwitches(entries)
	a.checkIntraPlaylistSwitches(entries)
	sort.SliceStable(a.findings, func(i, j int) bool {
		if a.findings[i].PlaylistID != a.findings[j].PlaylistID {
			return a.findings[i].PlaylistID < a.findings[j].PlaylistID
		}
		if a.findings[i].ItemIndex != a.findings[j].ItemIndex {
			return a.findings[i].ItemIndex < a.findings[j].ItemIndex
		}
		if a.findings[i].AudioPID != a.findings[j].AudioPID {
			return a.findings[i].AudioPID < a.findings[j].AudioPID
		}
		return a.findings[i].Kind < a.findings[j].Kind
	})
	return a.findings
}

func (a *Analyzer) buildEntries() []entry {
	var out []entry
	for _, pl := range a.manifest.Playlists {
		for i := range pl.Items {
			out = append(out, a.resolveEntry(pl, i))
		}
	}
	return out
}

func (a *Analyzer) add(f Finding) {
	a.findings = append(a.findings, f)
}
