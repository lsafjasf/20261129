package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"psipmap"
)

var errConflictFound = errors.New("error conflict found")

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		if errors.Is(err, errConflictFound) {
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "psipmap:", err)
		os.Exit(2)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("psipmap", flag.ContinueOnError)
	flags.SetOutput(stderr)
	jsonOutput := flags.Bool("json", false, "write the structured report as JSON")
	ignoreCRC := flags.Bool("ignore-crc", false, "accept PSI sections with an invalid CRC")
	failOnError := flags.Bool("fail-on-error", false, "exit with status 1 when an error conflict is found")
	flags.Usage = func() {
		fmt.Fprintf(stderr, "usage: psipmap [-json] [-ignore-crc] [-fail-on-error] capture.ts|-\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return fmt.Errorf("exactly one MPEG-TS input is required")
	}

	path := flags.Arg(0)
	var input io.Reader = stdin
	var file *os.File
	if path != "-" {
		opened, err := os.Open(path)
		if err != nil {
			return err
		}
		file = opened
		defer file.Close()
		input = file
	}

	report, err := psipmap.AnalyzeTransportStream(input, psipmap.Options{IgnoreCRC: *ignoreCRC})
	if err != nil {
		return err
	}
	if *jsonOutput {
		if err := psipmap.WriteJSON(stdout, report); err != nil {
			return err
		}
	} else if err := psipmap.WriteText(stdout, report); err != nil {
		return err
	}

	if *failOnError {
		for _, conflict := range report.Conflicts {
			if conflict.Severity == psipmap.SeverityError {
				return errConflictFound
			}
		}
	}
	return nil
}
