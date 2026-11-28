package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"dvbepg"
)

func main() {
	inputPath := flag.String("input", "-", "JSON file containing an event array or a Snapshot; - reads stdin")
	all := flag.Bool("all", false, "include cancellation tombstones")
	pretty := flag.Bool("pretty", true, "indent JSON output")
	flag.Parse()

	if err := run(*inputPath, *all, *pretty, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "dvbepg:", err)
		os.Exit(2)
	}
}

func run(inputPath string, includeCancelled, pretty bool, input io.Reader, output io.Writer) error {
	data, err := readInput(inputPath, input)
	if err != nil {
		return err
	}

	merger := dvbepg.NewMerger()
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("input is empty")
	}
	switch trimmed[0] {
	case '[':
		var events []dvbepg.Event
		if err := json.Unmarshal(trimmed, &events); err != nil {
			return fmt.Errorf("decode event array: %w", err)
		}
		merger.ApplyAll(events)
	case '{':
		var snapshot dvbepg.Snapshot
		if err := json.Unmarshal(trimmed, &snapshot); err != nil {
			return fmt.Errorf("decode snapshot: %w", err)
		}
		if snapshot.Events == nil {
			return errors.New("object input must be a snapshot with an events array")
		}
		merger.ApplySnapshot(snapshot)
	default:
		return errors.New("input must be a JSON array or snapshot object")
	}

	events := merger.Events()
	if includeCancelled {
		events = merger.AllEvents()
	}
	encoder := json.NewEncoder(output)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	encoder.SetEscapeHTML(false)
	return encoder.Encode(events)
}

func readInput(path string, input io.Reader) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(input)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}
