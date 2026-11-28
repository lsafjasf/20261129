package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"sceneaudio"
)

type result struct {
	Plan         sceneaudio.TransitionPlan `json:"plan"`
	EnergyReport sceneaudio.EnergyReport   `json:"energyReport"`
}

func main() {
	asJSON := flag.Bool("json", false, "emit machine-readable JSON")
	direction := flag.String("direction", "both", "dry-to-hall, hall-to-dry, or both")
	flag.Parse()

	pairs, err := choosePairs(*direction)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	results := make([]result, 0, len(pairs))
	failed := false
	for _, pair := range pairs {
		plan, err := sceneaudio.PlanTransition(pair.source, pair.target,
			sceneaudio.DefaultTransitionConfig())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		report := plan.ValidateEnergy()
		item := result{
			Plan:         plan,
			EnergyReport: report,
		}
		results = append(results, item)
		if !report.Pass {
			failed = true
		}
	}

	if *asJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(results); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if failed {
			os.Exit(1)
		}
		return
	}
	printResults(results)
	if failed {
		os.Exit(1)
	}
}

type pair struct {
	source sceneaudio.RoomResponse
	target sceneaudio.RoomResponse
}

func choosePairs(direction string) ([]pair, error) {
	dry := dryStudio()
	hall := largeHall()
	switch direction {
	case "dry-to-hall":
		return []pair{{source: dry, target: hall}}, nil
	case "hall-to-dry":
		return []pair{{source: hall, target: dry}}, nil
	case "both":
		return []pair{
			{source: dry, target: hall},
			{source: hall, target: dry},
		}, nil
	default:
		return nil, fmt.Errorf("unknown direction %q", direction)
	}
}

func dryStudio() sceneaudio.RoomResponse {
	return sceneaudio.RoomResponse{
		Name:                 "dry-studio",
		ResponseLength:       120 * time.Millisecond,
		EarlyReflectionDelay: 6 * time.Millisecond,
		DirectGain:           1,
		EarlyGain:            0.12,
		TailGain:             0.05,
		SourcePosition:       sceneaudio.Vec3{X: 0, Y: 0, Z: 1.5},
	}
}

func largeHall() sceneaudio.RoomResponse {
	return sceneaudio.RoomResponse{
		Name:                 "large-hall",
		ResponseLength:       2800 * time.Millisecond,
		EarlyReflectionDelay: 35 * time.Millisecond,
		PreDelay:             20 * time.Millisecond,
		DirectGain:           1,
		EarlyGain:            0.38,
		TailGain:             0.24,
		SourcePosition:       sceneaudio.Vec3{X: 4, Y: -1, Z: 8},
		ListenerPosition:     sceneaudio.Vec3{X: 0, Y: 0, Z: 4},
	}
}

func printResults(results []result) {
	for i, item := range results {
		if i > 0 {
			fmt.Println()
		}
		plan := item.Plan
		fmt.Printf("%s -> %s\n", plan.Source, plan.Target)
		fmt.Printf("  response length : %s\n", plan.ResponseLength)
		fmt.Printf("  pre-delay       : %s\n", plan.PreDelay)
		fmt.Printf("  direct fade     : %s .. %s (%s)\n",
			plan.Fade.Start, plan.Fade.End, plan.Fade.Duration())
		fmt.Printf("  target wet fade : %s .. %s\n",
			plan.TargetWetFade.Start, plan.TargetWetFade.End)
		fmt.Printf("  position ramp   : %s .. %s\n",
			plan.PositionRamp.Start, plan.PositionRamp.End)
		fmt.Printf("  object position : %+v -> %+v\n",
			plan.SourcePosition, plan.TargetPosition)
		fmt.Printf("  path delay delta: %s\n", plan.PathDelayDelta)
		fmt.Printf("  energy boundary : %s\n", item.EnergyReport.Summary())
	}
}
