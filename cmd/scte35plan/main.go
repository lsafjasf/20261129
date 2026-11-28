package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"scte35planner/hls"
	"scte35planner/planner"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "scte35plan:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("scte35plan", flag.ContinueOnError)
	flags.SetOutput(stderr)
	playlistPath := flags.String("playlist", "", "HLS media playlist path, or - for stdin")
	format := flags.String("format", "json", "output format: json or text")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *playlistPath == "" && flags.NArg() > 0 {
		*playlistPath = flags.Arg(0)
	}
	if *playlistPath == "" {
		return fmt.Errorf("missing playlist (pass -playlist PATH or a positional PATH)")
	}

	var playlist *hls.Playlist
	var err error
	if *playlistPath == "-" {
		playlist, err = hls.ParsePlaylist(os.Stdin)
	} else {
		playlist, err = hls.ParseFile(*playlistPath)
	}
	if err != nil {
		return err
	}

	schedule, err := planner.Build(playlist, planner.Options{})
	if err != nil {
		return err
	}
	switch *format {
	case "json":
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(schedule)
	case "text":
		writeSummary(stdout, schedule)
		return nil
	default:
		return fmt.Errorf("unknown output format %q", *format)
	}
}

func writeSummary(writer io.Writer, schedule *planner.Schedule) {
	fmt.Fprintf(writer, "segments=%d playlist_duration=%.3fs ad_breaks=%d\n",
		len(schedule.Segments), schedule.Segments[len(schedule.Segments)-1].End, len(schedule.AdBreaks))
	for _, ad := range schedule.AdBreaks {
		eventID := "none"
		if ad.EventID != nil {
			eventID = fmt.Sprintf("%d", *ad.EventID)
		}
		fmt.Fprintf(writer,
			"event=%s cue=%.3fs ad_start=%.3fs segment=%d resume=%.3fs segment=%d duration=%.3fs "+
				"pts_adjustment=%d start_correction=%.3fs resume_correction=%.3fs\n",
			eventID, ad.CueTime, ad.AdStart, ad.AdStartSegment, ad.ProgramResume, ad.ResumeSegment,
			ad.Duration, ad.PTSAdjustment, ad.StartCorrection, ad.ResumeCorrection)
	}
	for _, duplicate := range schedule.Duplicates {
		eventID := "none"
		if duplicate.EventID != nil {
			eventID = fmt.Sprintf("%d", *duplicate.EventID)
		}
		fmt.Fprintf(writer, "duplicate_ignored event=%s first_segment=%d repeat_segment=%d\n",
			eventID, duplicate.FirstSegIndex, duplicate.RepeatSegIdx)
	}
	for _, warning := range schedule.Warnings {
		fmt.Fprintln(writer, "warning:", warning)
	}
}
