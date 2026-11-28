package bd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DiscoverPlaylists accepts a BDMV directory, a disc root containing BDMV, a
// PLAYLIST directory, or one .mpls file.
func DiscoverPlaylists(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if !strings.EqualFold(filepath.Ext(path), ".mpls") {
			return nil, fmt.Errorf("%s is not an .mpls file", path)
		}
		return []string{path}, nil
	}

	candidates := []string{
		filepath.Join(path, "PLAYLIST"),
		filepath.Join(path, "BDMV", "PLAYLIST"),
	}
	if strings.EqualFold(filepath.Base(path), "PLAYLIST") {
		candidates = append([]string{path}, candidates...)
	}
	for _, dir := range candidates {
		files, err := mplsFiles(dir)
		if err == nil && len(files) > 0 {
			return files, nil
		}
	}
	return nil, fmt.Errorf("no MPLS playlists found under %s", path)
}

func mplsFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() && strings.EqualFold(filepath.Ext(entry.Name()), ".mpls") {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

// InspectPath performs a read-only inspection of one disc or playlist path.
func InspectPath(path string) (*Report, error) {
	files, err := DiscoverPlaylists(path)
	if err != nil {
		return nil, err
	}

	report := &Report{
		Source:    path,
		Playlists: make([]PlaylistReport, 0),
		Findings:  make([]Finding, 0),
	}
	clips := make(map[string]clipResult)
	for _, file := range files {
		playlist, err := inspectPlaylist(file, clips)
		if err != nil {
			report.Findings = append(report.Findings, Finding{
				Severity: "error",
				Code:     "PLAYLIST_INVALID",
				Playlist: filepath.Base(file),
				Message:  err.Error(),
			})
			continue
		}
		report.Playlists = append(report.Playlists, playlist)
		report.Findings = append(report.Findings, playlist.Findings...)
	}
	report.finalize()
	if len(report.Playlists) == 0 && len(report.Findings) == 0 {
		return nil, fmt.Errorf("no playlists could be inspected")
	}
	return report, nil
}

type clipResult struct {
	info *ClipInfo
	err  error
}

func inspectPlaylist(path string, clips map[string]clipResult) (PlaylistReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return PlaylistReport{}, fmt.Errorf("read %s: %w", path, err)
	}
	pl, err := ParseMPLS(data)
	if err != nil {
		return PlaylistReport{}, fmt.Errorf("parse MPLS: %w", err)
	}

	report := PlaylistReport{
		Path:         path,
		Version:      pl.Version,
		PlaybackType: pl.PlaybackType,
		PlayItems:    make([]PlayItemReport, 0, len(pl.PlayItems)),
		Marks:        make([]MarkReport, 0, len(pl.Marks)),
		Chapters:     make([]ChapterReport, 0),
	}
	inspector := &playlistInspector{
		playlistPath: path,
		report:       &report,
		clips:        clips,
	}

	starts := make([]uint64, len(pl.PlayItems))
	var duration uint64
	for i := range pl.PlayItems {
		pi := &pl.PlayItems[i]
		starts[i] = duration
		if pi.OutTime >= pi.InTime {
			duration += uint64(pi.OutTime - pi.InTime)
		}
		item := inspector.inspectPlayItem(pi)
		report.PlayItems = append(report.PlayItems, item)
	}
	report.Duration = duration
	report.DurationText = FormatTicks(duration)

	for i := range pl.Marks {
		mark := &pl.Marks[i]
		item := inspector.inspectMark(mark, starts, &report.PlayItems)
		report.Marks = append(report.Marks, item)
		if mark.IsChapter() {
			report.Chapters = append(report.Chapters, ChapterReport{
				Number:       len(report.Chapters) + 1,
				Mark:         mark.Index,
				PlayItemRef:  int(mark.PlayItemRef),
				TimeTicks:    mark.Time,
				Time:         FormatTicks(uint64(mark.Time)),
				Timeline:     item.Timeline,
				TimelineText: FormatTicks(item.Timeline),
				Status:       item.Status,
			})
		}
	}
	inspector.checkChapterOrder()
	return report, nil
}

type playlistInspector struct {
	playlistPath string
	report       *PlaylistReport
	clips        map[string]clipResult
}

func (x *playlistInspector) add(severity, code string, item, mark *int, clip string, ticks *uint32, message string) {
	x.report.Findings = append(x.report.Findings, Finding{
		Severity: severity,
		Code:     code,
		Playlist: filepath.Base(x.playlistPath),
		PlayItem: item,
		Mark:     mark,
		ClipID:   clip,
		Ticks:    ticks,
		Message:  message,
	})
}

func (x *playlistInspector) inspectPlayItem(pi *PlayItem) PlayItemReport {
	out := PlayItemReport{
		Index:               pi.Index,
		ClipID:              pi.ClipID,
		CodecID:             pi.CodecID,
		STCID:               pi.STCID,
		InTime:              pi.InTime,
		OutTime:             pi.OutTime,
		In:                  FormatTicks(uint64(pi.InTime)),
		Out:                 FormatTicks(uint64(pi.OutTime)),
		ConnectionCondition: pi.ConnectionCondition,
		MultiAngle:          pi.MultiAngle,
		Streams:             pi.Streams,
		Counts:              pi.Counts,
		Playable:            true,
	}
	if pi.OutTime > pi.InTime {
		out.Duration = uint64(pi.OutTime - pi.InTime)
		out.DurationText = FormatTicks(out.Duration)
	} else {
		x.add("error", "PI_EMPTY_RANGE", intRef(pi.Index), nil, pi.ClipID,
			ticksRef(pi.InTime), fmt.Sprintf("PlayItem %d has in_time >= out_time", pi.Index))
		out.Playable = false
	}

	clip, err := x.loadClip(pi.ClipID)
	if err != nil {
		code := "PI_CLIPINFO_MISSING"
		if !errors.Is(err, os.ErrNotExist) {
			code = "PI_CLIPINFO_INVALID"
		}
		x.add("error", code, intRef(pi.Index), nil, pi.ClipID, nil,
			fmt.Sprintf("PlayItem %d clip information is unavailable: %v", pi.Index, err))
		out.Playable = false
		return out
	}
	if len(clip.Segments) == 0 {
		x.add("warning", "PI_SEGMENTINFO_MISSING", intRef(pi.Index), nil, pi.ClipID, nil,
			fmt.Sprintf("PlayItem %d clip has no STC segment information", pi.Index))
		return out
	}

	segment, ok := clip.SegmentForSTC(pi.STCID)
	if !ok {
		x.add("error", "PI_STC_NOT_FOUND", intRef(pi.Index), nil, pi.ClipID,
			ticksRef(pi.InTime),
			fmt.Sprintf("PlayItem %d references missing STC %d", pi.Index, pi.STCID))
		out.Playable = false
		segment, ok = clip.SegmentContaining(pi.InTime)
		if !ok {
			return out
		}
	}
	out.Segment = segmentInfo(segment)
	x.checkPlayItemBoundary(pi, segment, &out)
	return out
}

func (x *playlistInspector) checkPlayItemBoundary(pi *PlayItem, segment Segment, out *PlayItemReport) {
	if pi.InTime < segment.PresentationStart {
		x.add("error", "PI_IN_BEFORE_SEGMENT", intRef(pi.Index), nil, pi.ClipID,
			ticksRef(pi.InTime),
			fmt.Sprintf("PlayItem %d in_time %s precedes STC %d start %s",
				pi.Index, FormatTicks(uint64(pi.InTime)), segment.STCID,
				FormatTicks(uint64(segment.PresentationStart))))
		out.Playable = false
	}
	if pi.InTime >= segment.PresentationEnd {
		x.add("error", "PI_IN_AFTER_SEGMENT", intRef(pi.Index), nil, pi.ClipID,
			ticksRef(pi.InTime),
			fmt.Sprintf("PlayItem %d in_time %s is outside STC %d end %s",
				pi.Index, FormatTicks(uint64(pi.InTime)), segment.STCID,
				FormatTicks(uint64(segment.PresentationEnd))))
		out.Playable = false
	}
	if pi.OutTime <= segment.PresentationStart {
		x.add("error", "PI_OUT_BEFORE_SEGMENT", intRef(pi.Index), nil, pi.ClipID,
			ticksRef(pi.OutTime),
			fmt.Sprintf("PlayItem %d out_time %s precedes STC %d start %s",
				pi.Index, FormatTicks(uint64(pi.OutTime)), segment.STCID,
				FormatTicks(uint64(segment.PresentationStart))))
		out.Playable = false
	}
	if pi.OutTime > segment.PresentationEnd {
		x.add("error", "PI_OUT_AFTER_SEGMENT", intRef(pi.Index), nil, pi.ClipID,
			ticksRef(pi.OutTime),
			fmt.Sprintf("PlayItem %d out_time %s exceeds STC %d end %s",
				pi.Index, FormatTicks(uint64(pi.OutTime)), segment.STCID,
				FormatTicks(uint64(segment.PresentationEnd))))
		out.Playable = false
	}
}

func segmentInfo(segment Segment) *SegmentInfo {
	return &SegmentInfo{
		STCID:             segment.STCID,
		PCRPID:            segment.PCRPID,
		SPNStart:          segment.SPNStart,
		PresentationStart: segment.PresentationStart,
		PresentationEnd:   segment.PresentationEnd,
		Start:             FormatTicks(uint64(segment.PresentationStart)),
		End:               FormatTicks(uint64(segment.PresentationEnd)),
	}
}

func (x *playlistInspector) loadClip(clipID string) (*ClipInfo, error) {
	path, err := x.clipPath(clipID)
	if err != nil {
		return nil, err
	}
	if cached, ok := x.clips[path]; ok {
		return cached.info, cached.err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		x.clips[path] = clipResult{err: err}
		return nil, err
	}
	info, err := ParseCLPI(data)
	x.clips[path] = clipResult{info: info, err: err}
	return info, err
}

func (x *playlistInspector) clipPath(clipID string) (string, error) {
	if len(clipID) != 5 {
		return "", fmt.Errorf("invalid clip id %q", clipID)
	}
	for _, c := range clipID {
		if c < '0' || c > '9' {
			return "", fmt.Errorf("invalid clip id %q", clipID)
		}
	}

	bdmv := filepath.Dir(filepath.Dir(x.playlistPath))
	dir := filepath.Join(bdmv, "CLIPINF")
	for _, ext := range []string{".clpi", ".CLPI"} {
		path := filepath.Join(dir, clipID+ext)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.EqualFold(entry.Name(), clipID+".clpi") {
			return filepath.Join(dir, entry.Name()), nil
		}
	}
	return "", fmt.Errorf("%s: %w", filepath.Join(dir, clipID+".clpi"), os.ErrNotExist)
}

func (x *playlistInspector) inspectMark(mark *Mark, starts []uint64, items *[]PlayItemReport) MarkReport {
	out := MarkReport{
		Index:       mark.Index,
		Type:        mark.Type,
		Chapter:     mark.IsChapter(),
		PlayItemRef: int(mark.PlayItemRef),
		Time:        mark.Time,
		TimeText:    FormatTicks(uint64(mark.Time)),
		Status:      "ok",
	}
	if int(mark.PlayItemRef) >= len(*items) {
		out.Status = "invalid"
		x.add("error", "MARK_PLAYITEM_NOT_FOUND", nil, intRef(mark.Index), "",
			ticksRef(mark.Time),
			fmt.Sprintf("Mark %d references missing PlayItem %d", mark.Index, mark.PlayItemRef))
		return out
	}

	pi := &(*items)[mark.PlayItemRef]
	out.Timeline = starts[mark.PlayItemRef]
	if mark.Time >= pi.InTime {
		out.Timeline += uint64(mark.Time - pi.InTime)
		out.TimelineOK = mark.Time <= pi.OutTime
	}

	if mark.Time < pi.InTime {
		out.Status = "invalid"
		x.add("error", "MARK_BEFORE_PLAYITEM", nil, intRef(mark.Index), pi.ClipID,
			ticksRef(mark.Time),
			fmt.Sprintf("Mark %d time %s precedes PlayItem %d in_time %s",
				mark.Index, out.TimeText, mark.PlayItemRef, pi.In))
	}
	if mark.Time > pi.OutTime {
		out.Status = "invalid"
		x.add("error", "MARK_AFTER_PLAYITEM", nil, intRef(mark.Index), pi.ClipID,
			ticksRef(mark.Time),
			fmt.Sprintf("Mark %d time %s exceeds PlayItem %d out_time %s",
				mark.Index, out.TimeText, mark.PlayItemRef, pi.Out))
	}
	if pi.Segment != nil &&
		(mark.Time < pi.Segment.PresentationStart || mark.Time > pi.Segment.PresentationEnd) {
		out.Status = "invalid"
		x.add("error", "MARK_OUTSIDE_SEGMENT", nil, intRef(mark.Index), pi.ClipID,
			ticksRef(mark.Time),
			fmt.Sprintf("Mark %d time %s is outside STC %d segment [%s, %s]",
				mark.Index, out.TimeText, pi.Segment.STCID, pi.Segment.Start, pi.Segment.End))
	}
	return out
}

func (x *playlistInspector) checkChapterOrder() {
	var previous *ChapterReport
	for i := range x.report.Chapters {
		current := &x.report.Chapters[i]
		if previous != nil && current.Status == "ok" && previous.Status == "ok" &&
			current.Timeline < previous.Timeline {
			x.add("warning", "CHAPTER_ORDER", nil, intRef(current.Mark), "",
				ticksRef(current.TimeTicks),
				fmt.Sprintf("Chapter %d timeline %s precedes chapter %d at %s",
					current.Number, current.TimelineText,
					previous.Number, previous.TimelineText))
		}
		previous = current
	}
}
