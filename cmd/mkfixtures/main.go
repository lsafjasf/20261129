package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"ttxrecover/internal/teststream"
)

func main() {
	dir := flag.String("dir", "testdata", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	files := []struct {
		name string
		data []byte
	}{
		{"subtitles.ts", teststream.Clean()},
		{"bad_pes.ts", teststream.FirstBad()},
	}
	for _, file := range files {
		path := filepath.Join(*dir, file.name)
		if err := os.WriteFile(path, file.data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d bytes\n", path, len(file.data))
	}
}
