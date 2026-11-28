// Command kdmaudit audits an encrypted DCP manifest for KDM targeting
// readiness. It never parses certificate or key payloads; only opaque
// identifiers are compared.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"kdmaudit/internal/analyze"
	"kdmaudit/internal/model"
)

func main() {
	jsonOut := flag.Bool("json", false, "emit the report as JSON")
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

	sevRank := map[string]int{"info": 0, "warning": 1, "error": 2}
	rank, ok := sevRank[*minSeverity]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown severity %q\n", *minSeverity)
		os.Exit(2)
	}

	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read manifest: %v\n", err)
		os.Exit(2)
	}
	var pkg model.Package
	if err := json.Unmarshal(data, &pkg); err != nil {
		fmt.Fprintf(os.Stderr, "parse manifest: %v\n", err)
		os.Exit(2)
	}

	report, err := analyze.Run(pkg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(2)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "encode report: %v\n", err)
			os.Exit(2)
		}
	} else {
		printText(report, rank)
	}

	for _, f := range report.Findings {
		if f.Severity == analyze.SeverityError {
			os.Exit(1)
		}
	}
}

func printText(report *analyze.Report, minRank int) {
	rank := map[analyze.Severity]int{
		analyze.SeverityInfo:    0,
		analyze.SeverityWarning: 1,
		analyze.SeverityError:   2,
	}
	fmt.Printf("Package %s (%s)\n", report.PackageID, report.Label)
	fmt.Printf("Media complete: %t | encrypted key ids: %d\n\n", report.MediaComplete, report.EncryptedKeyCount)

	for _, f := range report.Findings {
		if rank[f.Severity] < minRank {
			continue
		}
		fmt.Println(f.String())
	}

	fmt.Println("\nProjector decryption impact:")
	blocked := 0
	for _, impact := range report.Impacts {
		status := "OK"
		if !impact.CanDecrypt {
			status = "BLOCKED"
			blocked++
		}
		fmt.Printf("- %s [%s] %s @ %s\n", impact.ProjectorID, status, impact.Name, impact.Venue)
		for _, reason := range impact.Reasons {
			fmt.Printf("    reason: %s\n", reason)
		}
		for _, kid := range impact.MissingKeyIDs {
			fmt.Printf("    missing key id: %s\n", kid)
		}
	}
	if blocked == 0 {
		fmt.Println("(no projector is blocked)")
	}
}
