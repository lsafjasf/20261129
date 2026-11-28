package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"ttxrecover"
)

func main() {
	pid := flag.Int("pid", 0, "teletext PID (0 auto-detects private_stream_1)")
	packetSize := flag.Int("packet-size", 188, "transport packet size (188, 192, 204)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: ttxscan [-pid N] [-packet-size N] FILE|-")
		os.Exit(2)
	}

	var input io.Reader = os.Stdin
	if flag.Arg(0) != "-" {
		file, err := os.Open(flag.Arg(0))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer file.Close()
		input = file
	}

	report, err := teletext.DecodeWithOptions(input, teletext.Options{
		PID:        *pid,
		PacketSize: *packetSize,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
