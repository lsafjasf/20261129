package main

import (
	"flag"
	"fmt"
	"os"

	"fmp4"
)

func main() {
	outPath := flag.String("out", "", "write the trusted prefix to this file ('-' for stdout)")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: fmp4check [-out PATH] file.mp4\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read: %v\n", err)
		os.Exit(2)
	}
	result := fmp4.Inspect(data)
	if result.Issue == nil {
		fmt.Printf("valid: %d fragment(s), last sequence %d, %d bytes\n",
			len(result.Fragments), result.LastSequenceNumber, result.ValidEnd)
	} else {
		fmt.Printf("invalid: %v\n", result.Issue)
		fmt.Printf("trusted prefix: %d of %d bytes (%d complete fragment(s))\n",
			result.ValidEnd, len(data), len(result.Fragments))
	}

	if *outPath != "" {
		if err := writePrefix(*outPath, result.Prefix); err != nil {
			fmt.Fprintf(os.Stderr, "write: %v\n", err)
			os.Exit(2)
		}
	}
	if result.Issue != nil {
		os.Exit(1)
	}
}

func writePrefix(path string, prefix []byte) error {
	if path == "-" {
		_, err := os.Stdout.Write(prefix)
		return err
	}
	return os.WriteFile(path, prefix, 0o644)
}
