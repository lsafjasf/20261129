package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"av1grain/av1"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "inspect":
		inspect(os.Args[2:])
	case "compare":
		compare(os.Args[2:])
	case "repair":
		repair(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: av1grain inspect [-json] FILE")
	fmt.Fprintln(os.Stderr, "       av1grain compare [-json] SOURCE REMUXED")
	fmt.Fprintln(os.Stderr, "       av1grain repair -o OUTPUT SOURCE REMUXED")
}

func inspect(args []string) {
	flags := flag.NewFlagSet("inspect", flag.ExitOnError)
	asJSON := flags.Bool("json", false, "emit JSON")
	_ = flags.Parse(args)
	if flags.NArg() != 1 {
		flags.Usage()
		os.Exit(2)
	}
	data, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		fatal(err)
	}
	stream, err := av1.ParseStream(data)
	if err != nil {
		fatal(err)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(stream); err != nil {
			fatal(err)
		}
		return
	}
	printStream(stream)
}

func printStream(stream *av1.Stream) {
	seq := stream.Sequence
	fmt.Printf("format=%s bytes=%d coded_frames=%d displays=%d\n",
		stream.Format, stream.ByteLength, len(stream.Frames), len(stream.Displays))
	fmt.Printf("sequence: %dx%d profile=%d bitdepth=%d range=%d subsampling=%t,%t grain_present=%t\n",
		seq.MaxWidth, seq.MaxHeight, seq.Profile, seq.BitDepth, seq.ColorRange,
		seq.SubsamplingX, seq.SubsamplingY, seq.FilmGrainParamsPresent)
	for display, idx := range stream.Displays {
		frame := stream.Frames[idx]
		grain := "none"
		if frame.FilmGrain != nil && frame.FilmGrain.Apply {
			grain = fmt.Sprintf("apply seed=%d points=%d/%d+%d update=%t",
				frame.FilmGrain.Seed, frame.FilmGrain.NumYPoints,
				frame.FilmGrain.NumUVPoints[0], frame.FilmGrain.NumUVPoints[1],
				frame.FilmGrain.Update)
		}
		source := "-"
		if frame.GrainSourceFrame != nil {
			source = fmt.Sprintf("%d", *frame.GrainSourceFrame)
		}
		fmt.Printf("display %d: frame=%d type=%s show=%t existing=%t grain=%s source=%s\n",
			display, frame.Index, frame.FrameType, frame.ShowFrame,
			frame.ShowExistingFrame, grain, source)
	}
	for _, diagnostic := range stream.Diagnostics {
		fmt.Printf("%s [%s] %s\n", diagnostic.Severity, diagnostic.Code, diagnostic.Message)
	}
}

func compare(args []string) {
	flags := flag.NewFlagSet("compare", flag.ExitOnError)
	asJSON := flags.Bool("json", false, "emit JSON")
	_ = flags.Parse(args)
	if flags.NArg() != 2 {
		flags.Usage()
		os.Exit(2)
	}
	sourceData, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		fatal(err)
	}
	targetData, err := os.ReadFile(flags.Arg(1))
	if err != nil {
		fatal(err)
	}
	source, err := av1.ParseStream(sourceData)
	if err != nil {
		fatal(fmt.Errorf("source: %w", err))
	}
	target, err := av1.ParseStream(targetData)
	if err != nil {
		fatal(fmt.Errorf("target: %w", err))
	}
	report := av1.CompareStreams(source, target)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(err)
		}
	} else {
		printCompare(report)
	}
	if !report.OK {
		os.Exit(1)
	}
}

func printCompare(report *av1.CompareReport) {
	fmt.Printf("source: %+v\n", report.Source)
	fmt.Printf("target: %+v\n", report.Target)
	fmt.Printf("grain: displays=%d source_with_grain=%d target_with_grain=%d lost=%d mismatched=%d binding_valid=%t\n",
		report.Grain.DisplayFrames, report.Grain.SourceWithGrain, report.Grain.TargetWithGrain,
		len(report.Grain.Lost), len(report.Grain.Mismatched), report.Grain.BindingValid)
	fmt.Printf("payload: frames=%d tiles_checked=%d tiles_unchanged=%d max_header_bit_delta=%d max_obu_payload_byte_delta=%d max_sample_byte_delta=%d\n",
		report.Payload.FramesCompared, report.Payload.TilePayloadsChecked,
		report.Payload.TilePayloadsUnchanged, report.Payload.MaxHeaderBitDelta,
		report.Payload.MaxOBUPayloadByteDelta, report.Payload.MaxSampleByteDelta)
	for _, loss := range report.Grain.Lost {
		fmt.Printf("lost grain: display=%d source_frame=%d target_frame=%d seed=%d\n",
			loss.Display, loss.SourceFrame, loss.TargetFrame, loss.SourceSeed)
	}
	for _, mismatch := range report.Grain.Mismatched {
		fmt.Printf("grain mismatch: display=%d seeds=%d->%d likely=%s matched_source_frame=%v\n",
			mismatch.Display, mismatch.SourceSeed, mismatch.TargetSeed,
			mismatch.LikelyBoundTo, mismatch.MatchedSourceFrame)
	}
	for _, diagnostic := range report.Diagnostics {
		fmt.Printf("%s [%s] %s\n", diagnostic.Severity, diagnostic.Code, diagnostic.Message)
	}
	if report.OK {
		fmt.Println("result: OK (film grain preserved and tile payloads byte-identical)")
	} else {
		fmt.Println("result: FAIL")
	}
}

func repair(args []string) {
	flags := flag.NewFlagSet("repair", flag.ExitOnError)
	outputPath := flags.String("o", "", "output IVF/OBU path")
	_ = flags.Parse(args)
	if flags.NArg() != 2 || *outputPath == "" {
		flags.Usage()
		os.Exit(2)
	}
	sourceData, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		fatal(err)
	}
	targetData, err := os.ReadFile(flags.Arg(1))
	if err != nil {
		fatal(err)
	}
	source, err := av1.ParseStream(sourceData)
	if err != nil {
		fatal(fmt.Errorf("source: %w", err))
	}
	target, err := av1.ParseStream(targetData)
	if err != nil {
		fatal(fmt.Errorf("target: %w", err))
	}
	result, err := av1.RepairFilmGrain(source, target)
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(*outputPath, result.Output, 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("repaired: frames=%d sequence_headers=%d output=%s bytes=%d\n",
		result.Frames, result.SequenceOBUs, *outputPath, len(result.Output))
	fmt.Printf("verification: grain_preserved=%t tile_payloads=%d/%d max_header_bit_delta=%d\n",
		result.Comparison.Grain.TargetWithGrain == result.Comparison.Grain.SourceWithGrain,
		result.Comparison.Payload.TilePayloadsUnchanged, result.Comparison.Payload.TilePayloadsChecked,
		result.Comparison.Payload.MaxHeaderBitDelta)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "av1grain:", err)
	os.Exit(1)
}
