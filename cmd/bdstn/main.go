// bdstn maps Blu-ray menu options to STN_table entries and real M2TS
// PIDs, and refuses menu submission on ambiguous or broken mappings.
//
// Usage:
//
//	bdstn <playlist.mpls> [--stream-dir DIR]
//
// Exit code is 1 when any PlayItem mapping is blocked.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"bdstn/internal/m2ts"
	"bdstn/internal/menu"
	"bdstn/internal/mpls"
)

func main() {
	streamDir := flag.String("stream-dir", "",
		"directory holding .m2ts clips (default: ../STREAM relative to the playlist)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: bdstn <playlist.mpls> [--stream-dir DIR]")
		os.Exit(2)
	}
	playlistPath := flag.Arg(0)

	data, err := os.ReadFile(playlistPath)
	if err != nil {
		fatal(err)
	}
	pl, err := mpls.Parse(data)
	if err != nil {
		fatal(err)
	}

	dir := *streamDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(playlistPath), "..", "STREAM")
	}
	resolve := func(clip string) (*m2ts.ProgramMap, error) {
		f, err := os.Open(filepath.Join(dir, clip+".m2ts"))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return m2ts.ParseProgramMap(f)
	}

	mappings, err := menu.Build(pl, resolve)
	if err != nil {
		fatal(err)
	}

	blocked := false
	for _, m := range mappings {
		printMapping(m)
		if !m.Submittable() {
			blocked = true
		}
	}
	if blocked {
		fmt.Println("\nRESULT: BLOCKED - menu submission refused")
		os.Exit(1)
	}
	fmt.Println("\nRESULT: OK - menu mapping is submittable")
}

func printMapping(m *menu.Mapping) {
	fmt.Printf("PlayItem clip=%s\n", m.ClipFile)
	fmt.Printf("  %-3s %-9s %-6s %-5s %-8s %s\n", "#", "kind", "lang", "PID", "coding", "flags")
	for _, o := range m.Options {
		flags := ""
		if o.Default {
			flags = "default"
		}
		fmt.Printf("  %-3d %-9s %-6s 0x%04X 0x%02X     %s\n",
			o.MenuIndex, o.Kind, langOrDash(o.Language), o.PID, o.CodingType, flags)
	}
	for _, is := range m.Issues {
		fmt.Printf("  [%s] %s\n", is.Severity, is.Message)
	}
	if len(m.Issues) == 0 {
		fmt.Println("  [OK] no issues")
	}
	fmt.Println()
}

func langOrDash(lang string) string {
	if lang == "" {
		return "-"
	}
	return lang
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "bdstn:", err)
	os.Exit(2)
}
