package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"bdav"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type options struct {
	clpi       string
	clip       string
	playlist   string
	pid        uint
	packetSize int
	asJSON     bool
	verifyOnly bool
	times      stringList
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	var opts options
	fs := flag.NewFlagSet("bdavchapter", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.clpi, "clpi", "", "CLPI file")
	fs.StringVar(&opts.clip, "clip", "", "M2TS/TS clip file")
	fs.StringVar(&opts.playlist, "playlist", "", "MPLS/RPLS playlist file")
	fs.UintVar(&opts.pid, "pid", 0, "video PID (default: primary video)")
	fs.IntVar(&opts.packetSize, "packet-size", 0, "source packet size: 192 or 188 (default: auto)")
	fs.BoolVar(&opts.asJSON, "json", false, "write a JSON report")
	fs.BoolVar(&opts.verifyOnly, "verify-only", false, "validate EP-map without resolving playlist marks")
	fs.Var(&opts.times, "chapter-time", "synthetic chapter time in 45 kHz ticks or HH:MM:SS.mmm (repeatable)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: bdavchapter [flags] [playlist] [clip] [clpi]\n")
		fmt.Fprintf(stderr, "       bdavchapter [flags] BDMV-or-BDAV-directory\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if err := applyPositionals(fs.Args(), &opts); err != nil {
		fmt.Fprintln(stderr, "input:", err)
		return 2
	}
	if err := resolvePaths(&opts); err != nil {
		fmt.Fprintln(stderr, "input:", err)
		return 2
	}
	return execute(opts, stdout, stderr)
}

func applyPositionals(args []string, opts *options) error {
	if len(args) > 3 {
		return fmt.Errorf("too many positional arguments")
	}
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err == nil && info.IsDir() {
			pl, err := findPlaylist(arg)
			if err != nil {
				return err
			}
			opts.playlist = pl
			continue
		}
		switch strings.ToLower(filepath.Ext(arg)) {
		case ".clpi":
			opts.clpi = arg
		case ".m2ts", ".mts", ".ts":
			opts.clip = arg
		case ".mpls", ".rpls":
			opts.playlist = arg
		default:
			return fmt.Errorf("cannot identify %q by extension", arg)
		}
	}
	return nil
}

func findPlaylist(root string) (string, error) {
	dirs := []string{root, filepath.Join(root, "PLAYLIST"), filepath.Join(root, "BDMV", "PLAYLIST"), filepath.Join(root, "BDAV", "PLAYLIST")}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var candidates []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".mpls" || ext == ".rpls" {
				candidates = append(candidates, filepath.Join(dir, e.Name()))
			}
		}
		sort.Strings(candidates)
		for _, candidate := range candidates {
			pl, err := bdav.OpenMPLS(candidate)
			if err == nil && len(pl.Chapters()) > 0 {
				return candidate, nil
			}
		}
		if len(candidates) > 0 {
			return candidates[0], nil
		}
	}
	return "", fmt.Errorf("no MPLS/RPLS playlist found under %s", root)
}

func resolvePaths(opts *options) error {
	removeEmpty := func(s string) string {
		if s == "" {
			return ""
		}
		abs, err := filepath.Abs(s)
		if err != nil {
			return s
		}
		return abs
	}
	opts.clpi = removeEmpty(opts.clpi)
	opts.clip = removeEmpty(opts.clip)
	opts.playlist = removeEmpty(opts.playlist)

	var clipID string
	if opts.playlist != "" {
		pl, err := bdav.OpenMPLS(opts.playlist)
		if err != nil {
			return fmt.Errorf("parse playlist: %w", err)
		}
		chapters := pl.Chapters()
		if len(chapters) > 0 {
			pi, err := pl.PlayItem(chapters[0].PlayItemRef)
			if err != nil {
				return err
			}
			clipID = pi.ClipID
		} else if len(pl.PlayItems) > 0 {
			clipID = pl.PlayItems[0].ClipID
		}
	}
	if opts.clip == "" && clipID != "" {
		opts.clip = locateClipFromPlaylist(opts.playlist, clipID)
	}
	if opts.clpi == "" && opts.clip != "" {
		opts.clpi = locateCLPI(opts.clip)
	}
	if opts.clip == "" && opts.clpi != "" {
		opts.clip = locateClip(opts.clpi)
	}
	if opts.clpi == "" {
		return fmt.Errorf("CLPI path is required (use -clpi or provide a BDMV/BDAV directory)")
	}
	if opts.clip == "" {
		return fmt.Errorf("clip path is required (use -clip or provide a BDMV/BDAV directory)")
	}
	if _, err := os.Stat(opts.clpi); err != nil {
		return fmt.Errorf("CLPI: %w", err)
	}
	if _, err := os.Stat(opts.clip); err != nil {
		return fmt.Errorf("clip: %w", err)
	}
	return nil
}

func locateClipFromPlaylist(playlist, clipID string) string {
	base := filepath.Dir(filepath.Dir(playlist))
	for _, root := range []string{base, filepath.Dir(filepath.Dir(base))} {
		for _, dir := range []string{filepath.Join(root, "STREAM"), filepath.Join(root, "BDAV", "STREAM"), filepath.Join(root, "BDMV", "STREAM")} {
			for _, ext := range []string{".m2ts", ".mts", ".ts"} {
				p := filepath.Join(dir, clipID+ext)
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
	}
	return ""
}

func locateCLPI(clip string) string {
	dir := filepath.Dir(clip)
	base := strings.TrimSuffix(filepath.Base(clip), filepath.Ext(clip))
	candidates := []string{
		filepath.Join(dir, base+".clpi"),
		filepath.Join(dir, "..", "CLIPINF", base+".clpi"),
		filepath.Join(dir, "..", "BDAV", "CLIPINF", base+".clpi"),
		filepath.Join(dir, "..", "BDMV", "CLIPINF", base+".clpi"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return filepath.Clean(p)
		}
	}
	return ""
}

func locateClip(clpi string) string {
	dir := filepath.Dir(clpi)
	base := strings.TrimSuffix(filepath.Base(clpi), filepath.Ext(clpi))
	candidates := []string{
		filepath.Join(dir, base+".m2ts"),
		filepath.Join(dir, "..", "STREAM", base+".m2ts"),
		filepath.Join(dir, "..", "BDAV", "STREAM", base+".m2ts"),
		filepath.Join(dir, "..", "BDMV", "STREAM", base+".m2ts"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return filepath.Clean(p)
		}
	}
	return ""
}

func execute(opts options, stdout, stderr io.Writer) int {
	clpi, err := bdav.OpenCLPI(opts.clpi)
	if err != nil {
		fmt.Fprintln(stderr, "parse CLPI:", err)
		return 2
	}
	scanOpts := bdav.ScanOptions{PacketSize: opts.packetSize}
	if len(clpi.EPStreams) > 0 {
		scanOpts.PIDs = make(map[uint16]bool, len(clpi.EPStreams))
		for _, ep := range clpi.EPStreams {
			scanOpts.PIDs[ep.PID] = true
		}
	}
	clip, err := bdav.OpenClip(opts.clip, scanOpts)
	if err != nil {
		fmt.Fprintln(stderr, "scan clip:", err)
		return 2
	}
	validation := bdav.Verify(clpi, clip, bdav.DefaultVerifyOptions())
	var chapters *bdav.ChapterReport
	var chapterErr error
	semanticError := false
	if !opts.verifyOnly {
		chapterOpts := bdav.ChapterOptions{PID: uint16(opts.pid)}
		if opts.playlist != "" {
			pl, err := bdav.OpenMPLS(opts.playlist)
			if err != nil {
				fmt.Fprintln(stderr, "parse playlist:", err)
				return 2
			}
			clipID := ""
			if len(pl.Chapters()) > 0 {
				if pi, piErr := pl.PlayItem(pl.Chapters()[0].PlayItemRef); piErr == nil {
					clipID = pi.ClipID
				}
			}
			chapters, chapterErr = bdav.ResolvePlaylistChapters(pl, clpi, clip, clipID, chapterOpts)
		} else if len(opts.times) > 0 {
			marks := make([]bdav.ClipMark, 0, len(opts.times))
			for _, s := range opts.times {
				t, err := bdav.ParseMediaTime(s)
				if err != nil {
					fmt.Fprintf(stderr, "chapter-time %q: %v\n", s, err)
					return 2
				}
				marks = append(marks, bdav.ClipMark{Type: 1, Time: t})
			}
			chapters, chapterErr = bdav.ResolveChapters(clpi, clip, marks, chapterOpts)
		} else if marks := clpi.Chapters(); len(marks) > 0 {
			chapters, chapterErr = bdav.ResolveChapters(clpi, clip, marks, chapterOpts)
		}
	}
	if chapterErr != nil {
		semanticError = true
	}
	valid := validation.Valid && !semanticError
	if chapters != nil {
		valid = valid && chapters.Valid
	}
	if opts.asJSON {
		payload := struct {
			CLPI       string                 `json:"clpi"`
			Clip       string                 `json:"clip"`
			Playlist   string                 `json:"playlist,omitempty"`
			Clock      string                 `json:"clock"`
			EPStreams  []bdav.EPStream        `json:"epStreams"`
			Validation *bdav.ValidationReport `json:"validation"`
			Chapters   *bdav.ChapterReport    `json:"chapters,omitempty"`
			Error      string                 `json:"error,omitempty"`
			Valid      bool                   `json:"valid"`
		}{
			CLPI: opts.clpi, Clip: opts.clip, Playlist: opts.playlist,
			Clock: "45kHz", EPStreams: clpi.EPStreams,
			Validation: validation, Chapters: chapters, Valid: valid,
		}
		if chapterErr != nil {
			payload.Error = chapterErr.Error()
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(payload); err != nil {
			fmt.Fprintln(stderr, "write JSON:", err)
			return 2
		}
	} else {
		writeText(stdout, opts, validation, chapters, chapterErr)
	}
	if valid {
		return 0
	}
	return 1
}

func writeText(w io.Writer, opts options, validation *bdav.ValidationReport, chapters *bdav.ChapterReport, chapterErr error) {
	fmt.Fprintf(w, "clip path=%s packet-size=%d packets=%d\n", opts.clip, validation.Clip.PacketSize, validation.Clip.CompletePackets)
	for _, stream := range validation.Streams {
		fmt.Fprintf(w, "ep-map pid=%d stream-type=%d entries=%d valid=%d\n",
			stream.PID, stream.StreamType, stream.Entries, stream.ValidEntries)
	}
	if chapters != nil {
		for _, m := range chapters.Mappings {
			fmt.Fprintf(w, "chapter index=%d target=%s spn=%d offset=%d media=%s pts90=%d pid=%d corrected=%t\n",
				m.Index, m.TargetTime, m.SPN, m.PacketOffset, m.MediaTime, m.PTS90, m.PID, m.Corrected)
		}
	}
	issues := append([]bdav.Issue(nil), validation.Issues...)
	if chapters != nil {
		issues = append(issues, chapters.Issues...)
	}
	bdav.SortIssues(issues)
	for _, issue := range issues {
		fmt.Fprintf(w, "issue severity=%s code=%s", issue.Severity, issue.Code)
		if issue.PID != nil {
			fmt.Fprintf(w, " pid=%d", *issue.PID)
		}
		if issue.SPN != nil {
			fmt.Fprintf(w, " spn=%d", *issue.SPN)
		}
		if issue.Entry != nil {
			fmt.Fprintf(w, " entry=%d", *issue.Entry)
		}
		fmt.Fprintf(w, ": %s\n", issue.Message)
	}
	fmt.Fprintf(w, "valid=%t\n", validation.Valid && (chapters == nil || chapters.Valid) && chapterErr == nil)
}
