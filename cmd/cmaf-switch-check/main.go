package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"cmafswitch"
)

func main() {
	manifestPath := flag.String("manifest", "", "path to switching-set JSON manifest")
	format := flag.String("format", "text", "output format: text or json")
	flag.Parse()

	if *manifestPath == "" {
		fmt.Fprintln(os.Stderr, "usage: cmaf-switch-check -manifest switching-set.json [-format text|json]")
		os.Exit(2)
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(os.Stderr, "unsupported format %q\n", *format)
		os.Exit(2)
	}

	report, err := cmafswitch.AnalyzeManifestFile(*manifestPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	if *format == "json" {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(2)
		}
	} else {
		printText(report)
	}
	if !report.Valid {
		os.Exit(1)
	}
}

func printText(report cmafswitch.Report) {
	fmt.Printf("switching set: %s\n", report.SwitchingSet)
	fmt.Printf("valid: %t\n\n", report.Valid)
	for _, representation := range report.Representations {
		track := representation.Init.Track
		fmt.Printf("[%s] %s\n", representation.ID, representation.InitPath)
		fmt.Printf("  track: id=%d handler=%s timescale=%d resolution=%s\n",
			track.ID, track.Handler, track.Timescale, track.DisplayResolution)
		codec := track.Codec.String
		if track.Codec.Profile != "" {
			codec += " (" + track.Codec.Profile + ")"
		}
		fmt.Printf("  codec: %s\n", codec)
		fmt.Printf("  init: sha256=%s size=%d\n", representation.Init.SHA256, representation.Init.Size)
		for _, diff := range representation.Differences {
			fmt.Printf("  reject %s: %s %s -> %s (%s)\n",
				diff.Reason, diff.Field, diff.A, diff.B, diff.Detail)
		}
	}

	for _, pair := range report.Pairs {
		fmt.Printf("\n[%s <-> %s] compatible=%t\n", pair.A, pair.B, pair.Compatible)
		if len(pair.Differences) == 0 {
			fmt.Println("  minimal differences: none")
		} else {
			fmt.Println("  minimal differences:")
			for _, diff := range pair.Differences {
				fmt.Printf("    %s: %s -> %s\n", diff.Field, diff.A, diff.B)
				if diff.Detail != "" {
					fmt.Printf("      %s\n", diff.Detail)
				}
			}
		}
		if len(pair.Rejections) > 0 {
			fmt.Println("  rejected:")
			for _, rejection := range pair.Rejections {
				fmt.Printf("    %s (%s)\n", rejection.Code, rejection.Field)
			}
		}
	}
}
