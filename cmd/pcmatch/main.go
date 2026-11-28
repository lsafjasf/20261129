package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"pcmatch"
)

func main() {
	params := pcmatch.DefaultParameters()
	flag.Float64Var(&params.VoxelSize, "voxel-size", params.VoxelSize, "spatial sampling and candidate-grid cell size")
	flag.Float64Var(&params.MatchRadius, "match-radius", params.MatchRadius, "maximum stable one-to-one matching distance")
	flag.Float64Var(&params.TeleportThreshold, "teleport-threshold", params.TeleportThreshold, "distance that marks a matched point as teleport")
	flag.Float64Var(&params.TeleportRadius, "teleport-radius", params.TeleportRadius, "search radius for possible teleport pairs")
	flag.IntVar(&params.SampleSize, "sample-size", params.SampleSize, "deterministic spatial sample cap; 0 uses all points")
	flag.Int64Var(&params.SampleSeed, "sample-seed", params.SampleSeed, "fixed seed for reproducible spatial sampling")
	flag.Float64Var(&params.HeatmapCell, "heatmap-cell", params.HeatmapCell, "XY reprojection error grid cell size")
	outputDir := flag.String("out", "out", "output directory")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: pcmatch [flags] previous.csv|ply current.csv|ply\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	if params.SampleSize < 0 {
		fmt.Fprintln(os.Stderr, "error: sample-size cannot be negative")
		os.Exit(2)
	}
	if err := run(flag.Arg(0), flag.Arg(1), *outputDir, params); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(prevPath, currPath, outputDir string, params pcmatch.Parameters) error {
	prev, err := pcmatch.LoadPoints(prevPath)
	if err != nil {
		return fmt.Errorf("load previous frame: %w", err)
	}
	curr, err := pcmatch.LoadPoints(currPath)
	if err != nil {
		return fmt.Errorf("load current frame: %w", err)
	}
	result, err := pcmatch.MatchFrames(prev, curr, params)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	if err := pcmatch.WriteMatches(filepath.Join(outputDir, "matches.csv"), result.Matches); err != nil {
		return err
	}
	if err := pcmatch.WriteEvents(filepath.Join(outputDir, "events.csv"), result.Events); err != nil {
		return err
	}
	if err := pcmatch.WriteErrorGrid(filepath.Join(outputDir, "reprojection_error_grid.csv"), result.ErrorGrid); err != nil {
		return err
	}
	if err := pcmatch.WriteErrorHeatmap(filepath.Join(outputDir, "reprojection_error.png"), result.ErrorGrid, params.HeatmapCell); err != nil {
		return err
	}
	if err := pcmatch.WriteSummary(filepath.Join(outputDir, "summary.json"), result); err != nil {
		return err
	}
	fmt.Printf("stable=%d teleport=%d appeared=%d disappeared=%d\n",
		result.Statistics.StableMatches,
		result.Statistics.TeleportMatches,
		result.Statistics.Appeared,
		result.Statistics.Disappeared,
	)
	fmt.Printf("samples prev=%d/%d curr=%d/%d outputs=%s\n",
		result.PrevSampleSize, result.PrevInputCount,
		result.CurrSampleSize, result.CurrInputCount, outputDir,
	)
	return nil
}
