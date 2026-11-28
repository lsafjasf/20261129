package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"volcal"
)

func main() {
	inPath := flag.String("in", "-", "input calibration JSON; - reads stdin")
	outPath := flag.String("out", "-", "output result JSON; - writes stdout")
	pretty := flag.Bool("pretty", true, "indent JSON output")
	failManual := flag.Bool("fail-on-manual", false, "exit with status 2 when any manual review item remains")
	flag.Parse()

	data, err := readInput(*inPath)
	if err != nil {
		fatal(err)
	}
	result, err := volcal.SolveJSON(data)
	if err != nil {
		fatal(err)
	}
	var out []byte
	if *pretty {
		out, err = json.MarshalIndent(result, "", "  ")
	} else {
		out, err = json.Marshal(result)
	}
	if err != nil {
		fatal(err)
	}
	out = append(out, '\n')
	if err := writeOutput(*outPath, out); err != nil {
		fatal(err)
	}
	if *failManual && result.Summary.ManualItemCount > 0 {
		os.Exit(2)
	}
}

func readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func writeOutput(path string, data []byte) error {
	if path == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "volcal:", err)
	os.Exit(1)
}
