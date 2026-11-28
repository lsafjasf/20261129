package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"spatial-audit/internal/spatial"
)

func main() {
	input := flag.String("in", "", "path to the audit case JSON file")
	pretty := flag.Bool("pretty", true, "print a human-readable summary in addition to JSON")
	flag.Parse()

	if *input == "" {
		fmt.Fprintln(os.Stderr, "missing -in: provide an audit case JSON file")
		os.Exit(2)
	}

	data, err := os.ReadFile(*input)
	if err != nil {
		fatal("read input: %v", err)
	}

	var c spatial.Case
	if err := json.Unmarshal(data, &c); err != nil {
		fatal("parse input: %v", err)
	}

	report, err := spatial.Audit(c)
	if err != nil {
		fatal("audit: %v", err)
	}

	out, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fatal("encode report: %v", err)
	}
	fmt.Println(string(out))

	if *pretty {
		spatial.PrintSummary(report, os.Stdout)
	}

	if !report.StrictPass {
		os.Exit(1)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}
