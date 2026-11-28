package crossfeed

import "math"

// Processor is a stateful stereo crossfeed. Create one with New and feed
// interleaved or de-interleaved frames through Process.
type Processor struct {
	cfg Config

	// Direct path acting on the Side component: an inter-aural delay followed
	// by the head-shadow low-pass. Dry and filtered side are blended with an
	// energy-conserving rotation (cos/sin).
	directLpf   onePoleLPF
	directDelay ringDelay

	// Early lateral reflection path, also Side-only: a darker low-pass, an
	// all-pass decorrelator and a longer arrival delay.
	reflLpf     onePoleLPF
	reflAllpass allpass
	reflDelay   ringDelay

	limiter peakLimiter

	// sideKeep = cos(theta), sideMix = sin(theta), with
	// sideKeep^2 + sideMix^2 == 1.
	sideKeep float64
	sideMix  float64
	reflGain float64
}

// New builds a Processor from cfg and validates/clamps its parameters.
func New(cfg Config) (*Processor, error) {
	if cfg.SampleRate <= 0 {
		return nil, errInvalid("SampleRate must be positive")
	}
	cfg.Amount = clamp01(cfg.Amount)
	cfg.ReflectionAmount = clamp01(cfg.ReflectionAmount)
	cfg.Ceiling = clamp01(cfg.Ceiling)
	if cfg.Ceiling == 0 {
		cfg.Ceiling = 0.95
	}

	theta := cfg.Amount * math.Pi / 2
	directMix := math.Sin(theta)

	p := &Processor{
		cfg: cfg,

		directLpf:   newOnePoleLPF(cfg.DirectCutoffHz, cfg.SampleRate),
		directDelay: newRingDelay(delaySamples(cfg.DirectDelaySec, cfg.SampleRate)),

		reflLpf:     newOnePoleLPF(cfg.ReflectionCutoffHz, cfg.SampleRate),
		reflAllpass: newAllpass(delaySamples(cfg.AllpassDelaySec, cfg.SampleRate), 0.7),
		reflDelay:   newRingDelay(delaySamples(cfg.ReflectionDelaySec, cfg.SampleRate)),

		limiter: newPeakLimiter(
			cfg.Ceiling,
			cfg.ReleaseSec,
			cfg.SampleRate,
			delaySamples(cfg.LookAheadSec, cfg.SampleRate),
		),

		sideKeep: math.Cos(theta),
		sideMix:  directMix,
		reflGain: cfg.ReflectionAmount,
	}
	return p, nil
}

// Latency returns the total processor latency in samples (limiter look-ahead;
// the crossfeed itself introduces only the configured acoustic delays, which
// are part of the effect rather than I/O latency).
func (p *Processor) Latency() int { return p.limiter.latency() }

// Config returns the processor configuration.
func (p *Processor) Config() Config { return p.cfg }

// Reset clears all internal filter and delay state.
func (p *Processor) Reset() {
	p.directLpf.reset()
	p.directDelay.reset()
	p.reflLpf.reset()
	p.reflAllpass.reset()
	p.reflDelay.reset()
	p.limiter.reset()
}

// Process applies crossfeed to a de-interleaved stereo buffer in place.
// left and right must have equal length. Speaker monitoring passes through
// untouched.
func (p *Processor) Process(left, right []float64) error {
	if len(left) != len(right) {
		return errInvalid("left and right must have equal length")
	}
	if p.cfg.Monitor == MonitorSpeaker {
		return nil
	}
	for i := range left {
		left[i], right[i] = p.processSample(left[i], right[i])
	}
	return nil
}

// ProcessInterleaved applies crossfeed to an interleaved stereo frame
// (L,R,L,R,...) in place.
func (p *Processor) ProcessInterleaved(frame []float64) error {
	if len(frame)%2 != 0 {
		return errInvalid("interleaved frame must contain an even number of samples")
	}
	if p.cfg.Monitor == MonitorSpeaker {
		return nil
	}
	for i := 0; i < len(frame); i += 2 {
		frame[i], frame[i+1] = p.processSample(frame[i], frame[i+1])
	}
	return nil
}

func (p *Processor) processSample(inL, inR float64) (float64, float64) {
	// Mid/Side decomposition. Mid carries coherent direct sound and centre
	// dialogue; Side carries lateral/ambient material. Mid passes through
	// untouched, guaranteeing L_out + R_out == L_in + R_in and keeping the
	// phantom centre solid regardless of the Side processing.
	mid := (inL + inR) * 0.5
	side := (inL - inR) * 0.5

	// Direct path: inter-aural delay then head-shadow low-pass, blended with
	// the dry Side through an energy-conserving rotation.
	filtered := p.directLpf.process(p.directDelay.process(side))
	directSide := p.sideKeep*side + p.sideMix*filtered

	// Early lateral reflection: darker, decorrelated Side added back with
	// opposite polarity per channel. It cancels out of the mono sum and can
	// never shift or hollow the centre.
	reflected := p.reflDelay.process(p.reflAllpass.process(p.reflLpf.process(side)))
	sideOut := directSide + p.reflGain*reflected

	outL := mid + sideOut
	outR := mid - sideOut

	// Safety: identical stereo-linked gain preserves L+R coherence.
	return p.limiter.process(outL, outR)
}
