package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"mcts/audit"
	"mcts/hevc"
)

type optionalUint struct {
	set bool
	val uint
}

func (o *optionalUint) String() string {
	if !o.set {
		return ""
	}
	return fmt.Sprint(o.val)
}

func (o *optionalUint) Set(s string) error {
	var v uint
	if _, err := fmt.Sscan(s, &v); err != nil {
		return err
	}
	o.set, o.val = true, v
	return nil
}

type commonFlags struct {
	mctsID        optionalUint
	mctsIndex     optionalUint
	json          bool
	noRequireIRAP bool
	requireMCTS   bool
}

func addCommonFlags(fs *flag.FlagSet, cf *commonFlags) {
	fs.Var(&cf.mctsID, "mcts-id", "select temporal MCTS by mcts_id")
	fs.Var(&cf.mctsIndex, "mcts-index", "select temporal MCTS by SEI set/tile index")
	fs.BoolVar(&cf.json, "json", false, "emit JSON")
	fs.BoolVar(&cf.noRequireIRAP, "no-require-irap", false, "do not require an IRAP resynchronization point")
	fs.BoolVar(&cf.requireMCTS, "require-mcts", true, "require a temporal MCTS SEI and selected set")
}

func (cf *commonFlags) options(checkExtract bool) audit.Options {
	opt := audit.Options{
		RequireStartIRAP:  !cf.noRequireIRAP,
		RequireMCTS:       cf.requireMCTS,
		CheckExtractReady: checkExtract,
	}
	if cf.mctsID.set {
		v := uint32(cf.mctsID.val)
		opt.MCTSID = &v
	}
	if cf.mctsIndex.set {
		v := int(cf.mctsIndex.val)
		opt.MCTSIndex = &v
	}
	return opt
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "inspect":
		err = runInspect(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	case "extract":
		err = runExtract(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcts:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage:
  mcts inspect [flags] <input.hevc|->   parse SPS/PPS/SEI/slices and audit
  mcts verify  [flags] <input.hevc|->   fail on MCTS/standalone/resync errors
  mcts extract [flags] -o <out.hevc> <input.hevc|->

Flags:
  --mcts-id N          select temporal MCTS by mcts_id
  --mcts-index N       select temporal MCTS by SEI set/tile index
  --json               JSON output (inspect/verify)
  --no-require-irap    allow a stream without an IRAP at its start
  --require-mcts       require MCTS SEI (default true for inspect/extract)`)
}

func runInspect(args []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return err
	}
	stream, err := readStream(fs.Args())
	if err != nil {
		return err
	}
	report, err := audit.Analyze(stream, cf.options(false))
	if err != nil {
		return err
	}
	if cf.json {
		return writeJSON(os.Stdout, buildOutput(stream, report))
	}
	printHuman(stream, report)
	return nil
}

func runVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	cf.requireMCTS = false
	checkExtract := fs.Bool("check-extract", false, "require extraction-ready replacement parameter sets")
	if err := fs.Parse(args); err != nil {
		return err
	}
	stream, err := readStream(fs.Args())
	if err != nil {
		return err
	}
	report, err := audit.Analyze(stream, cf.options(*checkExtract))
	if err != nil {
		return err
	}
	if cf.json {
		if err := writeJSON(os.Stdout, buildOutput(stream, report)); err != nil {
			return err
		}
	} else {
		printHuman(stream, report)
	}
	if report.Errors > 0 {
		return fmt.Errorf("%d verification error(s), %d warning(s)", report.Errors, report.Warnings)
	}
	return nil
}

func runExtract(args []string) error {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	outPath := fs.String("o", "", "output Annex B file")
	var maxTID optionalUint
	fs.Var(&maxTID, "max-temporal-id", "drop VCL NAL units above this TemporalId")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *outPath == "" {
		return errors.New("extract requires -o <out.hevc>")
	}
	if !cf.mctsID.set && !cf.mctsIndex.set {
		return errors.New("extract requires --mcts-id or --mcts-index; tile-coordinate cropping is intentionally unsupported")
	}
	stream, err := readStream(fs.Args())
	if err != nil {
		return err
	}
	opt := cf.options(true)
	report, err := audit.Analyze(stream, opt)
	if err != nil {
		return err
	}
	if report.Errors > 0 {
		printHuman(stream, report)
		return fmt.Errorf("refusing extraction: %d conformance error(s)", report.Errors)
	}
	target, err := audit.FindTarget(stream, opt)
	if err != nil {
		return err
	}
	extractOpt := audit.ExtractOptions{}
	if maxTID.set {
		v := uint8(maxTID.val)
		extractOpt.MaxTemporalID = &v
	}
	data, err := audit.Extract(stream, target, extractOpt)
	if err != nil {
		return err
	}
	extracted, err := hevc.ParseStream(data)
	if err != nil {
		return fmt.Errorf("generated stream does not parse: %w", err)
	}
	post := audit.Options{RequireStartIRAP: !cf.noRequireIRAP, RequireMCTS: false}
	postReport, err := audit.Analyze(extracted, post)
	if err != nil {
		return err
	}
	if postReport.Errors > 0 {
		printHuman(extracted, postReport)
		return fmt.Errorf("generated stream failed post-extraction verification")
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		return err
	}
	if cf.json {
		return writeJSON(os.Stdout, map[string]any{
			"output":    *outPath,
			"nal_units": len(extracted.NALs),
			"report":    postReport,
		})
	}
	fmt.Printf("wrote %s (%d bytes, %d NAL units)\n", *outPath, len(data), len(extracted.NALs))
	return nil
}

func readStream(args []string) (*hevc.Stream, error) {
	if len(args) != 1 {
		return nil, errors.New("exactly one input file (or -) is required")
	}
	var data []byte
	var err error
	if args[0] == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(args[0])
	}
	if err != nil {
		return nil, err
	}
	return hevc.ParseStream(data)
}
