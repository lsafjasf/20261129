package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"av1prefix"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "inspect":
		inspect(os.Args[2:])
	case "repair":
		repair(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: av1prefix inspect [-json] <stream.obu>")
	fmt.Fprintln(os.Stderr, "       av1prefix repair <stream.obu> -o <prefix.obu>")
	os.Exit(2)
}

func inspect(args []string) {
	fs := flag.NewFlagSet("inspect", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "emit the full dependency report as JSON")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	data, err := os.ReadFile(fs.Arg(0))
	check(err)
	report := av1prefix.Analyze(data)
	if *asJSON {
		encoded, err := json.MarshalIndent(report, "", "  ")
		check(err)
		fmt.Println(string(encoded))
		return
	}
	fmt.Printf("bytes=%d obus=%d frames=%d tiles=%d\n", report.TotalBytes, len(report.OBUs), len(report.Frames), len(report.Tiles))
	for _, frame := range report.Frames {
		fmt.Printf("%s tu=%d key=%t complete=%t range=%d..%d tiles=%dx%d obus=%v\n",
			frame.ID, frame.TemporalUnit, frame.KeyFrame, frame.Complete,
			frame.StartOffset, frame.EndOffset, frame.TileCols, frame.TileRows, frame.OBUIDs)
		if frame.Error != "" {
			fmt.Printf("  error: %s\n", frame.Error)
		}
	}
	for _, issue := range report.Issues {
		fmt.Printf("issue %s/%s boundary=%d offset=%d frame=%s: %s\n",
			issue.Severity, issue.Kind, issue.BoundaryIndex, issue.Offset, issue.FrameID, issue.Message)
	}
	if report.FirstBreak != nil {
		fmt.Printf("first-break boundary=%d offset=%d frame=%s: %s\n",
			report.FirstBreak.BoundaryIndex, report.FirstBreak.Offset, report.FirstBreak.FrameID, report.FirstBreak.Reason)
	}
}

func repair(args []string) {
	fs := flag.NewFlagSet("repair", flag.ExitOnError)
	output := fs.String("o", "", "output OBU prefix")
	fs.Parse(args)
	if fs.NArg() != 1 || *output == "" {
		usage()
	}
	data, err := os.ReadFile(fs.Arg(0))
	check(err)
	prefix, err := av1prefix.RebuildPlayablePrefixBytes(data)
	check(err)
	check(os.WriteFile(*output, prefix.Data, 0o644))
	fmt.Printf("wrote %d bytes, %d frames, last=%s, source-end=%d\n",
		len(prefix.Data), prefix.FrameCount, prefix.LastFrameID, prefix.EndOffset)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
