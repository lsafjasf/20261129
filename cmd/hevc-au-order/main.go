package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"hevcau"
)

func main() {
	inputPath := flag.String("in", "-", "input HEVC stream (`-` for stdin)")
	outputPath := flag.String("out", "", "write the rebuilt stream to this path")
	format := flag.String("format", "auto", "input framing: auto, annexb, or length")
	lengthSize := flag.Int("length-size", 4, "NAL length field size for length-prefixed input")
	strict := flag.Bool("strict", false, "exit non-zero if unresolved dependency issues remain")
	flag.Parse()

	if *inputPath == "-" && flag.Arg(0) != "" {
		*inputPath = flag.Arg(0)
	}
	framing, err := parseFraming(*format)
	if err != nil {
		fatalf("%v", err)
	}
	data, err := readInput(*inputPath)
	if err != nil {
		fatalf("read input: %v", err)
	}

	stream, err := hevcau.Analyze(data, hevcau.Options{
		Framing:    framing,
		LengthSize: *lengthSize,
	})
	if err != nil {
		fatalf("parse HEVC stream: %v", err)
	}

	fmt.Print(hevcau.FormatReport(stream))

	if *outputPath != "" {
		fixed, err := stream.BytesAfter()
		if err != nil {
			fatalf("serialize rebuilt stream: %v", err)
		}
		if err := os.WriteFile(*outputPath, fixed, 0o644); err != nil {
			fatalf("write output: %v", err)
		}
		fmt.Printf("\nwrote rebuilt stream: %s\n", *outputPath)
	}

	if *strict && len(stream.AfterIssues()) > 0 {
		os.Exit(1)
	}
}

func parseFraming(s string) (hevcau.Framing, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto":
		return hevcau.FramingAuto, nil
	case "annexb", "annex-b", "h265", "hevc":
		return hevcau.FramingAnnexB, nil
	case "length", "length-prefixed", "mp4":
		return hevcau.FramingLength, nil
	default:
		return hevcau.FramingAuto, fmt.Errorf("unknown format %q (use auto, annexb, or length)", s)
	}
}

func readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "hevc-au-order: "+format+"\n", args...)
	os.Exit(2)
}
