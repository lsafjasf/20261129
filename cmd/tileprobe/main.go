package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"viewtile"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "request":
		return runRequest(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `usage:
  tileprobe validate <manifest.json> [-json]
  tileprobe request <manifest.json> -yaw <deg> -pitch <deg> -fov <deg> [options]

request options:
  -vfov <deg>       vertical FOV; derived from -aspect when omitted
  -aspect <ratio>   display aspect ratio (default 16/9)
  -time <sec>       playback time (default 0)
  -samples <n>      viewport audit rays per axis (default 65)
  -json             emit machine-readable JSON`)
}

type validateOutput struct {
	Manifest    string                          `json:"manifest"`
	Coverage    *viewtile.CoverageReport        `json:"coverage"`
	SegmentGaps map[string][]viewtile.TimeRange `json:"segment_gaps,omitempty"`
	OK          bool                            `json:"ok"`
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	jsonOutput := flags.Bool("json", false, "emit JSON")
	flagArgs, positionals, err := splitCommandArgs(args, nil)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := flags.Parse(flagArgs); err != nil {
		return 2
	}
	if len(positionals) != 1 {
		fmt.Fprintln(stderr, "validate requires exactly one manifest path")
		return 2
	}
	path := positionals[0]
	manifest, err := viewtile.LoadManifest(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	coverage, err := viewtile.AnalyzeCoverage(manifest)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	gaps := collectSegmentGaps(manifest)
	out := validateOutput{
		Manifest:    path,
		Coverage:    coverage,
		SegmentGaps: gaps,
		OK:          len(coverage.Missing) == 0 && len(coverage.Overlaps) == 0 && len(gaps) == 0,
	}
	if *jsonOutput {
		writeJSON(stdout, out)
	} else {
		printValidation(stdout, out)
	}
	if !out.OK {
		return 1
	}
	return 0
}

func collectSegmentGaps(m *viewtile.Manifest) map[string][]viewtile.TimeRange {
	gaps := make(map[string][]viewtile.TimeRange)
	if m.Duration <= 0 {
		return gaps
	}
	for _, tile := range m.Tiles {
		if tileGaps := viewtile.SegmentGaps(tile, m.Duration); len(tileGaps) > 0 {
			gaps[tile.ID] = tileGaps
		}
	}
	return gaps
}

func printValidation(w io.Writer, out validateOutput) {
	fmt.Fprintf(w, "manifest: %s\n", out.Manifest)
	fmt.Fprintf(w, "coverage: %.4f%% (%d/%d pixels)\n",
		out.Coverage.Coverage*100, out.Coverage.CoveredPixels, out.Coverage.SourcePixels)
	printRects(w, "missing coverage", out.Coverage.Missing)
	if len(out.Coverage.Overlaps) == 0 {
		fmt.Fprintln(w, "overlaps: none")
	} else {
		fmt.Fprintf(w, "overlaps: %d\n", len(out.Coverage.Overlaps))
		for i, overlap := range out.Coverage.Overlaps {
			if i >= 10 {
				fmt.Fprintf(w, "  ... %d more\n", len(out.Coverage.Overlaps)-10)
				break
			}
			fmt.Fprintf(w, "  x=%d y=%d w=%d h=%d tiles=%v\n",
				overlap.X, overlap.Y, overlap.Width, overlap.Height, overlap.TileIDs)
		}
	}
	if len(out.SegmentGaps) == 0 {
		fmt.Fprintln(w, "segment gaps: none")
	} else {
		ids := make([]string, 0, len(out.SegmentGaps))
		for id := range out.SegmentGaps {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		fmt.Fprintln(w, "segment gaps:")
		for _, id := range ids {
			fmt.Fprintf(w, "  %s: %v\n", id, out.SegmentGaps[id])
		}
	}
	if out.OK {
		fmt.Fprintln(w, "result: OK")
	} else {
		fmt.Fprintln(w, "result: INCOMPLETE")
	}
}

func printRects(w io.Writer, label string, rects []viewtile.Rectangle) {
	if len(rects) == 0 {
		fmt.Fprintf(w, "%s: none\n", label)
		return
	}
	fmt.Fprintf(w, "%s: %d\n", label, len(rects))
	for i, rect := range rects {
		if i >= 10 {
			fmt.Fprintf(w, "  ... %d more\n", len(rects)-10)
			break
		}
		fmt.Fprintf(w, "  x=%d y=%d w=%d h=%d\n", rect.X, rect.Y, rect.Width, rect.Height)
	}
}

type requestOutput struct {
	Request *viewtile.ViewportRequest `json:"request"`
	Audit   *viewtile.ViewportAudit   `json:"audit"`
	OK      bool                      `json:"ok"`
}

func runRequest(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("request", flag.ContinueOnError)
	flags.SetOutput(stderr)
	yaw := flags.Float64("yaw", 0, "yaw in degrees; positive right")
	pitch := flags.Float64("pitch", 0, "pitch in degrees; positive up")
	fov := flags.Float64("fov", 90, "horizontal FOV in degrees")
	vfov := flags.Float64("vfov", 0, "vertical FOV in degrees")
	aspect := flags.Float64("aspect", 16.0/9.0, "display aspect ratio")
	at := flags.Float64("time", 0, "playback time in seconds")
	samples := flags.Int("samples", 65, "viewport audit samples per axis")
	jsonOutput := flags.Bool("json", false, "emit JSON")
	valueFlags := map[string]bool{
		"yaw": true, "pitch": true, "fov": true, "vfov": true,
		"aspect": true, "time": true, "samples": true,
	}
	flagArgs, positionals, err := splitCommandArgs(args, valueFlags)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := flags.Parse(flagArgs); err != nil {
		return 2
	}
	if len(positionals) != 1 {
		fmt.Fprintln(stderr, "request requires exactly one manifest path")
		return 2
	}
	verticalFOV, err := resolveVFOV(*fov, *vfov, *aspect)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	viewport := viewtile.Viewport{Yaw: *yaw, Pitch: *pitch, HFOV: *fov, VFOV: verticalFOV}
	manifest, err := viewtile.LoadManifest(positionals[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	request, err := viewtile.SelectRequest(manifest, viewport, *at)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	audit, err := viewtile.AuditViewportTiles(manifest, viewport, request.SelectedTiles, *samples)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	out := requestOutput{
		Request: request,
		Audit:   audit,
		OK:      len(request.MissingSegments) == 0 && audit.Missing == 0,
	}
	if *jsonOutput {
		writeJSON(stdout, out)
	} else {
		printRequest(stdout, out)
	}
	if !out.OK {
		return 1
	}
	return 0
}

func resolveVFOV(hfov, vfov, aspect float64) (float64, error) {
	if vfov > 0 {
		return vfov, nil
	}
	if aspect <= 0 {
		return 0, errors.New("aspect must be positive when -vfov is omitted")
	}
	return 2 * atanDegrees(tanDegrees(hfov/2)/aspect), nil
}

func printRequest(w io.Writer, out requestOutput) {
	request := out.Request
	fmt.Fprintf(w, "viewport: yaw=%.3f pitch=%.3f hfov=%.3f vfov=%.3f time=%.3f\n",
		request.Viewport.Yaw, request.Viewport.Pitch,
		request.Viewport.HFOV, request.Viewport.VFOV, request.Time)
	fmt.Fprintf(w, "selected tiles (%d): %v\n", len(request.SelectedTiles), request.SelectedTiles)
	fmt.Fprintf(w, "required segments (%d):\n", len(request.Segments))
	for _, segment := range request.Segments {
		fmt.Fprintf(w, "  %s start=%.3f duration=%.3f tiles=%v\n",
			segment.URI, segment.Start, segment.Duration, segment.TileIDs)
	}
	if len(request.MissingSegments) > 0 {
		fmt.Fprintf(w, "missing segments at request time: %v\n", request.MissingSegments)
	}
	fmt.Fprintf(w, "viewport audit: coverage=%.4f%% missing=%d overlap=%d samples=%d\n",
		out.Audit.Coverage*100, out.Audit.Missing, out.Audit.Overlap, out.Audit.Samples)
	if out.OK {
		fmt.Fprintln(w, "result: OK")
	} else {
		fmt.Fprintln(w, "result: INCOMPLETE")
	}
}

func writeJSON(w io.Writer, value any) {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func splitCommandArgs(args []string, valueFlags map[string]bool) ([]string, []string, error) {
	var flags, positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		name := strings.TrimLeft(arg, "-")
		if equal := strings.IndexByte(name, '='); equal >= 0 {
			name = name[:equal]
		}
		flags = append(flags, arg)
		if valueFlags[name] && !strings.Contains(arg, "=") {
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("flag -%s requires a value", name)
			}
			i++
			flags = append(flags, args[i])
		}
	}
	return flags, positionals, nil
}
