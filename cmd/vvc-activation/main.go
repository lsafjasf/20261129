package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"vvcact"
)

func main() {
	jsonOut := flag.Bool("json", false, "write the timeline as indented JSON")
	format := flag.String("format", "auto", "input format: auto, annexb, or length-prefixed")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: vvc-activation [flags] [stream.266|-]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	opts := vvcact.Options{Format: vvcact.StreamFormat(*format)}
	var (
		report *vvcact.Report
		err    error
	)
	switch flag.NArg() {
	case 0, 1:
		path := "-"
		if flag.NArg() == 1 {
			path = flag.Arg(0)
		}
		if path == "-" {
			data, readErr := io.ReadAll(os.Stdin)
			if readErr != nil {
				fatal(readErr)
			}
			report, err = vvcact.AnalyzeWithOptions(data, opts)
		} else {
			report, err = vvcact.AnalyzeFile(path, opts)
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fatal(err)
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(err)
		}
		return
	}
	fmt.Print(report.String())
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "vvc-activation:", err)
	os.Exit(1)
}
