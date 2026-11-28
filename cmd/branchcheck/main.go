// Command branchcheck analyzes Blu-ray seamless-branching manifests and
// reports branch switches that duplicate or truncate audio due to segment
// reuse, entry-time and audio-preroll mismatches.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"bluraybranch/internal/analyze"
	"bluraybranch/internal/model"
)

func main() {
	jsonOut := flag.Bool("json", false, "emit findings as JSON")
	minSeverity := flag.String("severity", "info", "minimum severity to show: info|warning|error")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [--json] [--severity info|warning|error] manifest.json\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	threshold, err := severityRank(*minSeverity)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	raw, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read manifest: %v\n", err)
		os.Exit(2)
	}
	var m model.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		fmt.Fprintf(os.Stderr, "parse manifest: %v\n", err)
		os.Exit(2)
	}
	a, err := analyze.New(m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid manifest: %v\n", err)
		os.Exit(2)
	}
	findings := filter(a.Analyze(), threshold)

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(findings); err != nil {
			fmt.Fprintf(os.Stderr, "encode: %v\n", err)
			os.Exit(2)
		}
	} else {
		printText(findings)
	}

	for _, f := range findings {
		if f.Severity == analyze.SeverityError {
			os.Exit(1)
		}
	}
}

func severityRank(s string) (int, error) {
	switch s {
	case "info":
		return 0, nil
	case "warning":
		return 1, nil
	case "error":
		return 2, nil
	default:
		return 0, fmt.Errorf("invalid --severity %q", s)
	}
}

func filter(fs []analyze.Finding, threshold int) []analyze.Finding {
	rank := map[string]int{
		analyze.SeverityInfo:    0,
		analyze.SeverityWarning: 1,
		analyze.SeverityError:   2,
	}
	var out []analyze.Finding
	for _, f := range fs {
		if rank[f.Severity] >= threshold {
			out = append(out, f)
		}
	}
	return out
}

func printText(fs []analyze.Finding) {
	if len(fs) == 0 {
		fmt.Println("OK: no problematic branch switches found")
		return
	}
	counts := map[string]int{}
	for _, f := range fs {
		counts[f.Severity]++
		loc := f.ClipID
		if f.PlaylistID != "" {
			loc = fmt.Sprintf("%s#%d", f.PlaylistID, f.ItemIndex)
			if f.ClipID != "" {
				loc += " -> " + f.ClipID
			}
		}
		pid := ""
		if f.AudioPID != 0 {
			pid = fmt.Sprintf(" pid=%d", f.AudioPID)
		}
		fmt.Printf("[%-7s] %-38s %s%s\n    %s\n",
			stringsToUpper(f.Severity), f.Kind, loc, pid, f.Message)
	}
	fmt.Printf("\n%d finding(s): %d error(s), %d warning(s), %d info\n",
		len(fs), counts[analyze.SeverityError], counts[analyze.SeverityWarning], counts[analyze.SeverityInfo])
}

func stringsToUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}
