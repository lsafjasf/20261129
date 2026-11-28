package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestWriteTableHandlesFailuresAndWarnings(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()

	writeTable([]result{
		{Path: "bad.mov", Error: "inconsistent width"},
	})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "inconsistent width") {
		t.Fatalf("missing error in table output: %s", out)
	}
}
