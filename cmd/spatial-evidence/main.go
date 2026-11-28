package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"spatialevidence/acoustics"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "spatial-evidence: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "", "scenario JSON file")
	format := flag.String("format", "json", "output format: json or csv")
	outPath := flag.String("out", "", "output file (default stdout)")
	flag.Parse()

	if *configPath == "" {
		return fmt.Errorf("-config is required")
	}
	if *format != "json" && *format != "csv" {
		return fmt.Errorf("unsupported output format %q", *format)
	}

	data, err := os.ReadFile(*configPath)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	var scenario acoustics.Scenario
	if err := json.Unmarshal(data, &scenario); err != nil {
		return fmt.Errorf("decode config: %w", err)
	}
	report, err := acoustics.Analyze(scenario)
	if err != nil {
		return fmt.Errorf("analyze: %w", err)
	}

	out := io.Writer(os.Stdout)
	if *outPath != "" {
		file, err := os.Create(*outPath)
		if err != nil {
			return fmt.Errorf("create output: %w", err)
		}
		defer file.Close()
		out = file
	}
	if *format == "csv" {
		return writeCSV(out, report)
	}
	return writeJSON(out, report)
}

func writeJSON(w io.Writer, report acoustics.Report) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return fmt.Errorf("write JSON: %w", err)
	}
	return nil
}
