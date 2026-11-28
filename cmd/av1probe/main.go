package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	av1 "av1probe"
)

func main() {
	asJSON := flag.Bool("json", false, "write the complete report as JSON")
	check := flag.Bool("check", false, "exit with status 1 when the stream has issues")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(),
			"usage: %s [-json] [-check] [file|-]\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}

	var data []byte
	var err error
	if flag.NArg() == 0 || flag.Arg(0) == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(flag.Arg(0))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "read input:", err)
		os.Exit(2)
	}
	if len(data) >= 4 && string(data[:4]) == "DKIF" {
		data, err = av1.IVFPayload(bytes.NewReader(data))
		if err != nil {
			fmt.Fprintln(os.Stderr, "read IVF:", err)
			os.Exit(2)
		}
	}

	report, err := av1.Analyze(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "parse AV1:", err)
		os.Exit(2)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(os.Stderr, "write JSON:", err)
			os.Exit(2)
		}
	} else {
		writeText(report)
	}
	if *check && !report.Valid() {
		os.Exit(1)
	}
}

func writeText(report *av1.Report) {
	for _, ps := range report.ParameterSets {
		fmt.Printf("parameter-set generation=%d max=%dx%d hash=%s bytes=%d\n",
			ps.Generation, ps.MaxWidth, ps.MaxHeight, ps.Hash, len(ps.Data))
	}
	for _, frame := range report.Frames {
		size := "?x?"
		if frame.Width > 0 && frame.Height > 0 {
			size = fmt.Sprintf("%dx%d", frame.Width, frame.Height)
		}
		fmt.Printf("frame tu=%d index=%d type=%s size=%s codedWidth=%d render=%dx%d "+
			"config=%d parameter-set=%s valid=%t\n",
			frame.TemporalUnit, frame.Index, frame.FrameType, size,
			frame.CodedWidth, frame.RenderWidth, frame.RenderHeight,
			frame.ConfigGeneration, frame.ParameterSetHash, frame.Valid)
	}
	for _, tr := range report.Transitions {
		fmt.Printf("transition tu=%d frame=%d %dx%d(config %d) -> %dx%d(config %d) "+
			"legal=%t reason=%q\n",
			tr.TemporalUnit, tr.FrameIndex,
			tr.FromWidth, tr.FromHeight, tr.FromGeneration,
			tr.ToWidth, tr.ToHeight, tr.ToGeneration,
			tr.Legal, tr.Reason)
	}
	for _, issue := range report.Issues {
		fmt.Printf("issue tu=%d frame=%d config=%d kind=%s: %s\n",
			issue.TemporalUnit, issue.FrameIndex, issue.ConfigGeneration,
			issue.Kind, issue.Message)
	}
}
