package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	dnxprobe "dnxprobe"
)

type result struct {
	Path  string               `json:"path"`
	Info  *dnxprobe.StreamInfo `json:"info,omitempty"`
	Error string               `json:"error,omitempty"`
}

func main() {
	var (
		asJSON    = flag.Bool("json", false, "emit a JSON array instead of a table")
		pretty    = flag.Bool("pretty", false, "indent JSON output")
		workers   = flag.Int("workers", 1, "concurrent decode workers to account for")
		queue     = flag.Int("queue", 0, "decoded frames waiting outside workers")
		surface   = flag.String("surface", "native", "compositor surface: native, rgba8, or rgba16f")
		alignment = flag.Int("alignment", 256, "plane stride alignment in bytes")
		safety    = flag.Int("safety", 25, "extra peak-memory safety margin in percent")
		overhead  = flag.Uint64("overhead", 16<<20, "fixed decoder overhead per worker in bytes")
	)
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	cfg := dnxprobe.EstimateConfig{
		Workers:       *workers,
		QueuedFrames:  *queue,
		Surface:       dnxprobe.SurfaceFormat(strings.ToLower(*surface)),
		Alignment:     *alignment,
		SafetyPercent: *safety,
		FixedOverhead: *overhead,
	}
	paths, err := expandInputs(flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "dnxprobe:", err)
		os.Exit(2)
	}
	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "dnxprobe: no candidate media files found")
		os.Exit(2)
	}

	results := make([]result, 0, len(paths))
	failed := false
	for _, path := range paths {
		info, err := dnxprobe.ProbeFile(path, cfg)
		if err != nil {
			failed = true
			results = append(results, result{Path: path, Error: err.Error()})
			continue
		}
		results = append(results, result{Path: path, Info: &info})
	}

	if *asJSON {
		if err := writeJSON(results, *pretty); err != nil {
			fmt.Fprintln(os.Stderr, "dnxprobe:", err)
			os.Exit(2)
		}
	} else {
		writeTable(results)
	}
	if failed {
		os.Exit(1)
	}
}

func expandInputs(args []string) ([]string, error) {
	seen := map[string]bool{}
	var paths []string
	for _, arg := range args {
		st, err := os.Stat(arg)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			if !seen[arg] {
				seen[arg] = true
				paths = append(paths, arg)
			}
			continue
		}
		err = filepath.WalkDir(arg, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !candidateExtension(path) {
				return nil
			}
			if !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func candidateExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mov", ".qt", ".mp4", ".m4v", ".mxf", ".dnx", ".dnxhr", ".vc3":
		return true
	default:
		return false
	}
}

func writeJSON(results []result, pretty bool) error {
	enc := json.NewEncoder(os.Stdout)
	if pretty {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(results)
}

func writeTable(results []result) {
	fmt.Printf("%-44s %-12s %-8s %-6s %-7s %-6s %-14s %-14s %s\n",
		"FILE", "PROFILE", "DEPTH", "CHROMA", "ALPHA", "SIZE", "NATIVE/FRAME", "SAFE PEAK", "STATUS")
	for _, r := range results {
		if r.Info == nil {
			name := r.Path
			if len(name) > 44 {
				name = "..." + name[len(name)-41:]
			}
			fmt.Printf("%-44s %-12s %-8s %-6s %-7s %-6s %-14s %-14s %s\n",
				name, "-", "-", "-", "-", "-", "-", "-", r.Error)
			continue
		}
		i := r.Info
		alpha := "no"
		if i.Alpha {
			alpha = string(i.AlphaCompression)
		}
		status := "verified"
		if len(i.Warnings) > 0 {
			status = "verified (*)"
		}
		fmt.Printf("%-44s %-12s %-8s %-6s %-7s %-6s %-14s %-14s %s\n",
			r.Path,
			i.Profile,
			fmt.Sprintf("%d-bit", i.BitDepth),
			i.ChromaSampling,
			alpha,
			fmt.Sprintf("%dx%d", i.Width, i.Height),
			humanBytes(i.Resource.NativeFrameBytes),
			humanBytes(i.Resource.SafePeakBytes),
			status,
		)
	}
	for _, r := range results {
		if r.Info == nil {
			continue
		}
		for _, warning := range r.Info.Warnings {
			fmt.Fprintf(os.Stderr, "%s: warning: %s\n", r.Path, warning)
		}
	}
}

func humanBytes(v uint64) string {
	const (
		kib = 1 << 10
		mib = 1 << 20
		gib = 1 << 30
	)
	switch {
	case v >= gib:
		return fmt.Sprintf("%.2f GiB", float64(v)/gib)
	case v >= mib:
		return fmt.Sprintf("%.2f MiB", float64(v)/mib)
	case v >= kib:
		return fmt.Sprintf("%.1f KiB", float64(v)/kib)
	default:
		return fmt.Sprintf("%d B", v)
	}
}
