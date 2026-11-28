package sceneaudio

import (
	"fmt"
	"time"
)

// Ramp is a zero-slope transition window. ProgressAt returns 1 at End.
type Ramp struct {
	Start time.Duration `json:"start"`
	End   time.Duration `json:"end"`
}

func (r Ramp) Duration() time.Duration {
	if r.End <= r.Start {
		return 0
	}
	return r.End - r.Start
}

func (r Ramp) ProgressAt(t time.Duration) float64 {
	if r.Duration() <= 0 || t <= r.Start {
		if t >= r.End {
			return 1
		}
		return 0
	}
	if t >= r.End {
		return 1
	}
	return smootherStep(float64(t-r.Start) / float64(r.Duration()))
}

type TransitionConfig struct {
	// PreDelayRatio maps RT60 to the wet pre-delay of the destination.
	PreDelayRatio float64       `json:"preDelayRatio"`
	MinPreDelay   time.Duration `json:"minPreDelay"`
	MaxPreDelay   time.Duration `json:"maxPreDelay"`
	// ReflectionLeadFactor is how many early-reflection arrivals the fade must span.
	ReflectionLeadFactor float64 `json:"reflectionLeadFactor"`
	// TailFadeRatio is the minimum fraction of the longer RT60 spent fading.
	TailFadeRatio float64       `json:"tailFadeRatio"`
	MinFade       time.Duration `json:"minFade"`
	MaxFade       time.Duration `json:"maxFade"`
	// EnergyTolerance is the permitted overshoot over steady-state energy.
	EnergyTolerance float64 `json:"energyTolerance"`
	// MaxBoundaryStep is the largest permitted frame-to-frame energy change.
	MaxBoundaryStep float64 `json:"maxBoundaryStep"`
}

func DefaultTransitionConfig() TransitionConfig {
	return TransitionConfig{
		PreDelayRatio:        0.025,
		MinPreDelay:          8 * time.Millisecond,
		MaxPreDelay:          100 * time.Millisecond,
		ReflectionLeadFactor: 2.5,
		TailFadeRatio:        0.25,
		MinFade:              180 * time.Millisecond,
		MaxFade:              2 * time.Second,
		EnergyTolerance:      0.02,
		MaxBoundaryStep:      0.015,
	}
}

func (c TransitionConfig) withDefaults() TransitionConfig {
	defaults := DefaultTransitionConfig()
	if c.PreDelayRatio <= 0 {
		c.PreDelayRatio = defaults.PreDelayRatio
	}
	if c.MinPreDelay <= 0 {
		c.MinPreDelay = defaults.MinPreDelay
	}
	if c.MaxPreDelay <= 0 {
		c.MaxPreDelay = defaults.MaxPreDelay
	}
	if c.MaxPreDelay < c.MinPreDelay {
		c.MaxPreDelay = c.MinPreDelay
	}
	if c.ReflectionLeadFactor <= 0 {
		c.ReflectionLeadFactor = defaults.ReflectionLeadFactor
	}
	if c.TailFadeRatio <= 0 {
		c.TailFadeRatio = defaults.TailFadeRatio
	}
	if c.MinFade <= 0 {
		c.MinFade = defaults.MinFade
	}
	if c.MaxFade <= 0 {
		c.MaxFade = defaults.MaxFade
	}
	if c.MaxFade < c.MinFade {
		c.MaxFade = c.MinFade
	}
	if c.EnergyTolerance <= 0 {
		c.EnergyTolerance = defaults.EnergyTolerance
	}
	if c.MaxBoundaryStep <= 0 {
		c.MaxBoundaryStep = defaults.MaxBoundaryStep
	}
	return c
}

type TransitionPlan struct {
	Source string `json:"source"`
	Target string `json:"target"`

	ResponseLength time.Duration `json:"responseLength"`
	PreDelay       time.Duration `json:"preDelay"`
	SourcePreDelay time.Duration `json:"sourcePreDelay"`
	Fade           Ramp          `json:"fade"`
	SourceWetFade  Ramp          `json:"sourceWetFade"`
	TargetWetFade  Ramp          `json:"targetWetFade"`
	PositionRamp   Ramp          `json:"positionRamp"`
	CompleteAt     time.Duration `json:"completeAt"`

	SourcePosition Vec3          `json:"sourcePosition"`
	TargetPosition Vec3          `json:"targetPosition"`
	Listener       Vec3          `json:"listenerPosition"`
	PathDelayDelta time.Duration `json:"pathDelayDelta"`

	Config TransitionConfig `json:"config"`

	SourceResponse RoomResponse `json:"sourceResponse"`
	TargetResponse RoomResponse `json:"targetResponse"`
}

func PlanTransition(source, target RoomResponse, cfg TransitionConfig) (TransitionPlan, error) {
	source = source.normalized()
	target = target.normalized()
	if err := source.validate(); err != nil {
		return TransitionPlan{}, err
	}
	if err := target.validate(); err != nil {
		return TransitionPlan{}, err
	}
	cfg = cfg.withDefaults()

	targetPreDelay := clampDuration(
		maxDuration(
			target.PreDelay,
			scaleDuration(target.ResponseLength, cfg.PreDelayRatio),
		),
		cfg.MinPreDelay,
		cfg.MaxPreDelay,
	)
	responseLength := max(source.ResponseLength, target.ResponseLength)
	firstWetArrival := target.firstWetArrival(targetPreDelay)
	requiredFade := maxDuration(
		scaleDuration(responseLength, cfg.TailFadeRatio),
		scaleDuration(firstWetArrival, cfg.ReflectionLeadFactor),
	)

	sourcePathDelay := source.directPathDelay()
	targetPathDelay := target.directPathDelay()
	pathDelayDelta := targetPathDelay - sourcePathDelay
	if pathDelayDelta < 0 {
		pathDelayDelta = -pathDelayDelta
	}
	requiredFade = maxDuration(requiredFade, scaleDuration(pathDelayDelta, 2))
	fadeDuration := clampDuration(requiredFade, cfg.MinFade, cfg.MaxFade)

	fade := Ramp{Start: 0, End: fadeDuration}
	sourceWet := Ramp{Start: source.PreDelay, End: source.PreDelay + fadeDuration}
	targetWet := Ramp{Start: targetPreDelay, End: targetPreDelay + fadeDuration}
	positionRamp := Ramp{Start: fade.Start, End: fade.End}
	completeAt := maxDuration(fade.End, sourceWet.End, targetWet.End)

	return TransitionPlan{
		Source:         source.Name,
		Target:         target.Name,
		ResponseLength: responseLength,
		PreDelay:       targetPreDelay,
		SourcePreDelay: source.PreDelay,
		Fade:           fade,
		SourceWetFade:  sourceWet,
		TargetWetFade:  targetWet,
		PositionRamp:   positionRamp,
		CompleteAt:     completeAt,
		SourcePosition: source.SourcePosition,
		TargetPosition: target.SourcePosition,
		Listener:       target.ListenerPosition,
		PathDelayDelta: pathDelayDelta,
		Config:         cfg,
		SourceResponse: source,
		TargetResponse: target,
	}, nil
}

func (p TransitionPlan) SourceDirectGainAt(t time.Duration) float64 {
	return 1 - p.Fade.ProgressAt(t)
}

func (p TransitionPlan) TargetDirectGainAt(t time.Duration) float64 {
	return p.Fade.ProgressAt(t)
}

func (p TransitionPlan) SourceWetGainAt(t time.Duration) float64 {
	return 1 - p.SourceWetFade.ProgressAt(t)
}

func (p TransitionPlan) TargetWetGainAt(t time.Duration) float64 {
	return p.TargetWetFade.ProgressAt(t)
}

func (p TransitionPlan) PositionAt(t time.Duration) Vec3 {
	return p.SourcePosition.Lerp(p.TargetPosition, p.PositionRamp.ProgressAt(t))
}

func (p TransitionPlan) String() string {
	return fmt.Sprintf(
		"%s -> %s: pre-delay=%s fade=[%s,%s] wet=%s complete=%s energy=%s",
		p.Source,
		p.Target,
		p.PreDelay,
		p.Fade.Start,
		p.Fade.End,
		p.ResponseLength,
		p.CompleteAt,
		p.ValidateEnergy().Summary(),
	)
}

func smootherStep(x float64) float64 {
	x = clampFloat(x, 0, 1)
	return x * x * x * (x*(x*6-15) + 10)
}

func scaleDuration(value time.Duration, factor float64) time.Duration {
	if value <= 0 || factor <= 0 {
		return 0
	}
	return time.Duration(float64(value) * factor)
}

func maxDuration(values ...time.Duration) time.Duration {
	var result time.Duration
	for _, value := range values {
		if value > result {
			result = value
		}
	}
	return result
}
