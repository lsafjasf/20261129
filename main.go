package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"bdcheck/internal/bd"
)

func main() {
	jsonOutput := flag.Bool("json", false, "write the inspection report as JSON")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(),
			"Usage: bdcheck [-json] [BDMV directory | disc root | playlist.mpls]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	target := "."
	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	if flag.NArg() == 1 {
		target = flag.Arg(0)
	}

	report, err := bd.InspectPath(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bdcheck: %v\n", err)
		os.Exit(2)
	}

	if *jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "bdcheck: write JSON: %v\n", err)
			os.Exit(2)
		}
	} else {
		printReport(report)
	}
	if report.Summary.Errors > 0 {
		os.Exit(1)
	}
}

func printReport(report *bd.Report) {
	fmt.Printf("BDMV check: %s\n", report.Source)
	for _, playlist := range report.Playlists {
		fmt.Printf("\nPlaylist: %s (version %s, %s)\n",
			playlist.Path, playlist.Version, playlist.DurationText)

		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "  PI\tClip\tSTC\tIn\tOut\tDuration\tSegment\tStatus")
		for _, item := range playlist.PlayItems {
			segment := "-"
			if item.Segment != nil {
				segment = item.Segment.Start + ".." + item.Segment.End
			}
			status := "OK"
			if !item.Playable {
				status = "UNPLAYABLE"
			}
			fmt.Fprintf(tw, "  %d\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n",
				item.Index, item.ClipID, item.STCID, item.In, item.Out,
				item.DurationText, segment, status)
		}
		tw.Flush()

		for _, item := range playlist.PlayItems {
			printStreams(item)
		}
		printChapters(playlist)
	}

	if len(report.Findings) > 0 {
		fmt.Println("\nFindings:")
		for _, finding := range report.Findings {
			location := finding.Playlist
			if finding.PlayItem != nil {
				location += fmt.Sprintf(" PI=%d", *finding.PlayItem)
			}
			if finding.Mark != nil {
				location += fmt.Sprintf(" mark=%d", *finding.Mark)
			}
			fmt.Printf("  %-7s %-24s %s: %s\n",
				finding.Severity, finding.Code, location, finding.Message)
		}
	}

	summary := report.Summary
	fmt.Printf("\nSummary: %d playlist(s), %d play item(s), %d chapter(s), %d error(s), %d warning(s)\n",
		summary.Playlists, summary.PlayItems, summary.Chapters,
		summary.Errors, summary.Warnings)
	if summary.Errors == 0 {
		fmt.Println("Result: playable within parsed segment boundaries")
	} else {
		fmt.Println("Result: unplayable points found")
	}
}

func printStreams(item bd.PlayItemReport) {
	counts := item.Counts
	fmt.Printf("  PI %d streams: video=%d audio=%d pg=%d secondary-audio=%d\n",
		item.Index, counts.Video, counts.Audio, counts.PG, counts.SecondaryAudio)
	for _, stream := range item.Streams {
		fmt.Printf("    %-5s PID=0x%04X coding=0x%02X format=%d rate=%d lang=%s\n",
			stream.Category, stream.PID, stream.CodingType,
			stream.Format, stream.Rate, stream.Language)
	}
}

func printChapters(playlist bd.PlaylistReport) {
	if len(playlist.Chapters) == 0 {
		fmt.Printf("  Chapters: none (marks=%d)\n", len(playlist.Marks))
		return
	}
	fmt.Printf("  Chapters: %d (marks=%d)\n", len(playlist.Chapters), len(playlist.Marks))
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "    #\tMark\tPI\tPTS\tPlaylist time\tStatus")
	for _, chapter := range playlist.Chapters {
		status := "OK"
		if chapter.Status != "ok" {
			status = "OUTSIDE"
		}
		fmt.Fprintf(tw, "    %d\t%d\t%d\t%s\t%s\t%s\n",
			chapter.Number, chapter.Mark, chapter.PlayItemRef,
			chapter.Time, chapter.TimelineText, status)
	}
	tw.Flush()
}
