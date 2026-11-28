package sceneaudio

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func dryRoom() RoomResponse {
	return RoomResponse{
		Name:                 "dry-studio",
		ResponseLength:       120 * time.Millisecond,
		EarlyReflectionDelay: 6 * time.Millisecond,
		PreDelay:             0,
		DirectGain:           1,
		EarlyGain:            0.12,
		TailGain:             0.05,
		SourcePosition:       Vec3{X: 0, Y: 0, Z: 1.5},
		ListenerPosition:     Vec3{},
	}
}

func hallRoom() RoomResponse {
	return RoomResponse{
		Name:                 "large-hall",
		ResponseLength:       2800 * time.Millisecond,
		EarlyReflectionDelay: 35 * time.Millisecond,
		PreDelay:             20 * time.Millisecond,
		DirectGain:           1,
		EarlyGain:            0.38,
		TailGain:             0.24,
		SourcePosition:       Vec3{X: 4, Y: -1, Z: 8},
		ListenerPosition:     Vec3{X: 0, Y: 0, Z: 4},
	}
}

func TestPlanScalesWithResponseLength(t *testing.T) {
	cfg := DefaultTransitionConfig()
	small, err := PlanTransition(dryRoom(), dryRoom(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	large, err := PlanTransition(dryRoom(), hallRoom(), cfg)
	if err != nil {
		t.Fatal(err)
	}

	if large.PreDelay <= small.PreDelay {
		t.Fatalf("expected hall pre-delay %s to exceed dry pre-delay %s",
			large.PreDelay, small.PreDelay)
	}
	if large.Fade.Duration() <= small.Fade.Duration() {
		t.Fatalf("expected hall fade %s to exceed dry fade %s",
			large.Fade.Duration(), small.Fade.Duration())
	}
	if large.Fade.Duration() != 700*time.Millisecond {
		t.Fatalf("expected 25%% of 2.8s RT60, got %s", large.Fade.Duration())
	}
	if large.TargetWetFade.Start != large.PreDelay {
		t.Fatalf("target wet fade must start at its pre-delay: %s != %s",
			large.TargetWetFade.Start, large.PreDelay)
	}
	if large.PositionRamp != large.Fade {
		t.Fatalf("position and direct fades should share the response-derived window")
	}
}

func TestWetFadeCoversEarlyReflections(t *testing.T) {
	plan, err := PlanTransition(dryRoom(), hallRoom(), DefaultTransitionConfig())
	if err != nil {
		t.Fatal(err)
	}
	firstReflection := hallRoom().firstWetArrival(plan.PreDelay)
	remainingFade := plan.TargetWetFade.End - firstReflection
	if remainingFade < plan.TargetWetFade.Duration()/2 {
		t.Fatalf("first reflection arrives too late: %s of %s fade remains",
			remainingFade, plan.TargetWetFade.Duration())
	}
}

func TestPositionRampIsContinuous(t *testing.T) {
	plan, err := PlanTransition(dryRoom(), hallRoom(), DefaultTransitionConfig())
	if err != nil {
		t.Fatal(err)
	}
	const epsilon = 1e-9
	if got := plan.PositionAt(-time.Second); !got.Equal(plan.SourcePosition, epsilon) {
		t.Fatalf("before fade: got %+v", got)
	}
	if got := plan.PositionAt(plan.PositionRamp.End + time.Second); !got.Equal(plan.TargetPosition, epsilon) {
		t.Fatalf("after fade: got %+v", got)
	}

	const step = time.Millisecond
	maxStep := 0.0
	for t := plan.PositionRamp.Start; t <= plan.PositionRamp.End; t += step {
		maxStep = math.Max(maxStep,
			plan.PositionAt(t).Distance(plan.PositionAt(t-step)))
	}
	totalDistance := plan.SourcePosition.Distance(plan.TargetPosition)
	if maxStep > totalDistance*0.02 {
		t.Fatalf("position jump %.4f exceeds 2%% of path %.4f", maxStep, totalDistance)
	}
}

func TestTransitionBoundariesHaveNoEnergySpike(t *testing.T) {
	tests := []struct {
		name   string
		source RoomResponse
		target RoomResponse
	}{
		{name: "dry to hall", source: dryRoom(), target: hallRoom()},
		{name: "hall to dry", source: hallRoom(), target: dryRoom()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := PlanTransition(tc.source, tc.target, DefaultTransitionConfig())
			if err != nil {
				t.Fatal(err)
			}
			report := plan.ValidateEnergy()
			if !report.Pass {
				t.Fatalf("%s; peak=%g ceiling=%g maxStep=%g limit=%g",
					report.Summary(), report.PeakEnergy, report.EnergyCeiling,
					report.MaxStep, report.StepLimit)
			}
			if report.PeakRatio > 1 {
				t.Fatalf("peak ratio %.4f > 1", report.PeakRatio)
			}
		})
	}
}

func TestDirectGainsRemainUnity(t *testing.T) {
	plan, err := PlanTransition(dryRoom(), hallRoom(), DefaultTransitionConfig())
	if err != nil {
		t.Fatal(err)
	}
	const epsilon = 1e-12
	for at := time.Duration(0); at <= plan.Fade.End; at += 5 * time.Millisecond {
		sum := plan.SourceDirectGainAt(at) + plan.TargetDirectGainAt(at)
		if math.Abs(sum-1) > epsilon {
			t.Fatalf("direct gain sum at %s is %.15f", at, sum)
		}
	}
}

func TestEnergyBoundariesAcrossResponseSizes(t *testing.T) {
	lengths := []time.Duration{
		50 * time.Millisecond,
		500 * time.Millisecond,
		2800 * time.Millisecond,
		8000 * time.Millisecond,
	}
	for _, sourceLength := range lengths {
		for _, targetLength := range lengths {
			source := dryRoom()
			source.Name = "source"
			source.ResponseLength = sourceLength
			target := hallRoom()
			target.Name = "target"
			target.ResponseLength = targetLength
			plan, err := PlanTransition(source, target, DefaultTransitionConfig())
			if err != nil {
				t.Fatal(err)
			}
			if report := plan.ValidateEnergy(); !report.Pass {
				t.Fatalf("%s -> %s: %s", sourceLength, targetLength, report.Summary())
			}
		}
	}
}

func TestPlanJSONRoundTripCanBeValidated(t *testing.T) {
	plan, err := PlanTransition(dryRoom(), hallRoom(), DefaultTransitionConfig())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var decoded TransitionPlan
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if report := decoded.ValidateEnergy(); !report.Pass {
		t.Fatalf("round-tripped plan failed: %s", report.Summary())
	}
}

func TestEnergyValidatorRejectsAbruptCrossfade(t *testing.T) {
	plan, err := PlanTransition(dryRoom(), hallRoom(), DefaultTransitionConfig())
	if err != nil {
		t.Fatal(err)
	}
	plan.Fade = Ramp{Start: 50 * time.Millisecond, End: 51 * time.Millisecond}
	plan.SourceWetFade = Ramp{Start: 50 * time.Millisecond, End: 51 * time.Millisecond}
	plan.TargetWetFade = Ramp{Start: 50 * time.Millisecond, End: 51 * time.Millisecond}
	plan.CompleteAt = 51 * time.Millisecond
	report := plan.ValidateEnergy()
	if report.Pass {
		t.Fatal("expected abrupt crossfade to fail energy validation")
	}
}

func TestInvalidRoomRejected(t *testing.T) {
	room := dryRoom()
	room.ResponseLength = 0
	if _, err := PlanTransition(room, hallRoom(), TransitionConfig{}); err == nil {
		t.Fatal("expected invalid response length error")
	}
}
