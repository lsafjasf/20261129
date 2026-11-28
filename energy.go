package sceneaudio

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	energySampleStep = time.Millisecond
	energyRiseTime   = 2 * time.Millisecond
)

var earlyTapFactors = []float64{1, 1.7, 2.6}
var earlyTapWeights = []float64{1, 0.45, 0.2}

type EnergyReport struct {
	Pass          bool          `json:"pass"`
	PeakEnergy    float64       `json:"peakEnergy"`
	EnergyCeiling float64       `json:"energyCeiling"`
	PeakRatio     float64       `json:"peakRatio"`
	MaxStep       float64       `json:"maxStep"`
	StepLimit     float64       `json:"stepLimit"`
	Horizon       time.Duration `json:"horizon"`
	Failures      []string      `json:"failures,omitempty"`
}

func (r EnergyReport) Summary() string {
	if !r.Pass {
		return "FAIL (" + strings.Join(r.Failures, "; ") + ")"
	}
	return fmt.Sprintf("OK (peak ratio %.3f, step %.4f <= %.4f)",
		r.PeakRatio, r.MaxStep, r.StepLimit)
}

// ValidateEnergy uses a stationary broadband source and a coarse response
// envelope. It is intentionally independent of oscillator phase: the check
// targets gain discontinuities and delayed-component overlap at every ramp
// boundary, not the sound of one particular recording.
func (p TransitionPlan) ValidateEnergy() EnergyReport {
	cfg := p.Config.withDefaults()
	horizon := p.CompleteAt + p.ResponseLength
	if horizon <= 0 {
		horizon = energySampleStep
	}

	steady := math.Max(
		p.SourceResponse.steadyEnergy(),
		p.TargetResponse.steadyEnergy(),
	)
	ceiling := steady * (1 + cfg.EnergyTolerance)
	if ceiling < 1e-12 {
		ceiling = 1e-12
	}

	var peak float64
	var maxStep float64
	for t := time.Duration(0); t <= horizon; t += energySampleStep {
		energy := p.energyAt(t)
		peak = math.Max(peak, energy)
		if t > 0 {
			maxStep = math.Max(maxStep, math.Abs(energy-p.energyAt(t-energySampleStep)))
		}
	}

	boundaryStep := p.boundaryStep(horizon)
	maxStep = math.Max(maxStep, boundaryStep)

	report := EnergyReport{
		Pass:          true,
		PeakEnergy:    peak,
		EnergyCeiling: ceiling,
		PeakRatio:     peak / ceiling,
		MaxStep:       maxStep,
		StepLimit:     cfg.MaxBoundaryStep,
		Horizon:       horizon,
	}
	if peak > ceiling {
		report.Pass = false
		report.Failures = append(report.Failures,
			fmt.Sprintf("energy peak %.6f exceeds ceiling %.6f", peak, ceiling))
	}
	if maxStep > cfg.MaxBoundaryStep {
		report.Pass = false
		report.Failures = append(report.Failures,
			fmt.Sprintf("boundary energy step %.6f exceeds %.6f",
				maxStep, cfg.MaxBoundaryStep))
	}
	return report
}

func (p TransitionPlan) boundaryStep(horizon time.Duration) float64 {
	boundaries := []time.Duration{
		p.Fade.Start, p.Fade.End,
		p.SourceWetFade.Start, p.SourceWetFade.End,
		p.TargetWetFade.Start, p.TargetWetFade.End,
	}
	var result float64
	for _, boundary := range boundaries {
		if boundary < 0 || boundary > horizon {
			continue
		}
		before := boundary - energySampleStep
		if before < 0 {
			before = 0
		}
		after := boundary + energySampleStep
		if after > horizon {
			after = horizon
		}
		result = math.Max(result, math.Abs(p.energyAt(boundary)-p.energyAt(before)))
		result = math.Max(result, math.Abs(p.energyAt(after)-p.energyAt(boundary)))
	}
	return result
}

func (p TransitionPlan) energyAt(t time.Duration) float64 {
	sourceDirect := p.SourceDirectGainAt(t)
	targetDirect := p.TargetDirectGainAt(t)

	energy := sourceDirect * sourceDirect * p.SourceResponse.DirectGain * p.SourceResponse.DirectGain
	energy += targetDirect * targetDirect * p.TargetResponse.DirectGain * p.TargetResponse.DirectGain
	energy += p.wetEnergyAt(p.SourceResponse, p.SourcePreDelay, t, true)
	energy += p.wetEnergyAt(p.TargetResponse, p.PreDelay, t, false)
	return energy
}

func (p TransitionPlan) wetEnergyAt(
	room RoomResponse,
	preDelay time.Duration,
	t time.Duration,
	hasHistory bool,
) float64 {
	var energy float64
	for i, factor := range earlyTapFactors {
		delay := preDelay + scaleDuration(room.EarlyReflectionDelay, factor)
		delayGain, rise := p.delayedWetGain(t-delay, hasHistory)
		amplitude := room.EarlyGain * earlyTapWeights[i] * delayGain * rise
		energy += amplitude * amplitude
	}

	tailAge := t - (preDelay + room.EarlyReflectionDelay)
	if hasHistory {
		// The source tail is already established when the transition starts.
		tailAge = maxDuration(t, 0)
	} else if tailAge < 0 {
		tailAge = -1
	}
	if tailAge >= 0 {
		decay := math.Exp(-6.907755 * float64(tailAge) / float64(room.ResponseLength))
		tailDelay := preDelay + room.EarlyReflectionDelay
		delayGain, rise := p.delayedWetGain(t-tailDelay, hasHistory)
		amplitude := room.TailGain * delayGain * rise * math.Sqrt(decay)
		energy += amplitude * amplitude
	}
	return energy
}

func (p TransitionPlan) delayedWetGain(t time.Duration, source bool) (float64, float64) {
	if source {
		// The source room already has a history when the transition starts.
		// Its reflections therefore arrive fully formed at t=0.
		if t < 0 {
			return 1, 1
		}
		return p.SourceWetGainAt(t), 1
	}
	if t < 0 {
		return 0, 0
	}
	return p.TargetWetGainAt(t), riseGain(t)
}

func riseGain(age time.Duration) float64 {
	if age <= 0 {
		return 0
	}
	return smootherStep(float64(age) / float64(energyRiseTime))
}

func (r RoomResponse) steadyEnergy() float64 {
	energy := r.DirectGain * r.DirectGain
	for _, weight := range earlyTapWeights {
		amplitude := r.EarlyGain * weight
		energy += amplitude * amplitude
	}
	energy += r.TailGain * r.TailGain
	return energy
}

func (r EnergyReport) Error() error {
	if r.Pass {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(r.Failures, "; "))
}
