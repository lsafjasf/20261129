package main

import (
	"flag"
	"fmt"
	"os"

	"vvcsubpic/internal/vvc"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "gen":
		err = cmdGen(os.Args[2:])
	case "analyze":
		err = cmdAnalyze(os.Args[2:])
	case "extract":
		err = cmdExtract(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "VVC subpicture analyzer/extractor (H.266)")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  vvcsubpic gen -o sample.vvc")
	fmt.Fprintln(os.Stderr, "      Write the fixed sample bitstream (2x2 subpictures, tiles with")
	fmt.Fprintln(os.Stderr, "      entry points, IDR/CRA+RASL/GDR GOP structure).")
	fmt.Fprintln(os.Stderr, "  vvcsubpic analyze input.vvc")
	fmt.Fprintln(os.Stderr, "      Parse SPS/PPS subpicture info, entry points and reference")
	fmt.Fprintln(os.Stderr, "      dependencies; report groups that cannot be output independently.")
	fmt.Fprintln(os.Stderr, "  vvcsubpic extract input.vvc -subpic ID -o out.vvc [-raw]")
	fmt.Fprintln(os.Stderr, "      Extract one subpicture. Default rewrites SPS/PPS/slice headers")
	fmt.Fprintln(os.Stderr, "      into a cropped standalone stream; -raw keeps original parameter")
	fmt.Fprintln(os.Stderr, "      sets and only filters slices (sub-bitstream for inspection).")
}

func cmdGen(args []string) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	out := fs.String("o", "sample.vvc", "output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	data := vvc.GenerateSample()
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d bytes)\n", *out, len(data))
	return nil
}

func cmdAnalyze(args []string) error {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("analyze: need exactly one input file")
	}
	_, rep, err := loadAndAnalyze(fs.Arg(0))
	if err != nil {
		return err
	}
	fmt.Print(rep.Text())
	return nil
}

func cmdExtract(args []string) error {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	subpic := fs.Uint("subpic", 0, "subpicture id to extract")
	out := fs.String("o", "", "output file (required)")
	raw := fs.Bool("raw", false, "raw sub-bitstream (no SPS/PPS/slice-header rewrite)")
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
	if len(positional) != 1 || *out == "" {
		return fmt.Errorf("extract: need input file and -o output")
	}
	st, rep, err := loadAndAnalyze(positional[0])
	if err != nil {
		return err
	}
	data, err := vvc.Extract(st, rep, vvc.ExtractOptions{
		SubpicID:   uint32(*subpic),
		Standalone: !*raw,
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return err
	}
	mode := "standalone (rewritten SPS/PPS/slice headers)"
	if *raw {
		mode = "raw sub-bitstream"
	}
	fmt.Printf("wrote %s (%d bytes, %s)\n", *out, len(data), mode)
	return nil
}

func loadAndAnalyze(path string) (*vvc.Stream, *vvc.Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	st, err := vvc.ParseStream(data)
	if err != nil {
		return nil, nil, err
	}
	return st, vvc.Analyze(st), nil
}
