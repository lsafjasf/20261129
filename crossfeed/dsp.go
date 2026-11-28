package crossfeed

import "math"

// onePoleLPF is a first-order low-pass (RBJ one-pole) used to model head
// shadowing on the path that crosses around the head.
type onePoleLPF struct {
	a     float64
	state float64
}

func newOnePoleLPF(cutoffHz, sampleRate float64) onePoleLPF {
	if cutoffHz <= 0 {
		cutoffHz = 1
	}
	if cutoffHz >= sampleRate/2 {
		cutoffHz = sampleRate/2 - 1
	}
	a := 1 - math.Exp(-2*math.Pi*cutoffHz/sampleRate)
	return onePoleLPF{a: a}
}

func (f *onePoleLPF) process(x float64) float64 {
	f.state += f.a * (x - f.state)
	return f.state
}

func (f *onePoleLPF) reset() { f.state = 0 }

// allpass is a Schroeder all-pass that decorrelates the early lateral
// reflection while preserving its energy and spectral magnitude.
type allpass struct {
	buffer []float64
	idx    int
	g      float64
}

func newAllpass(delaySamples int, gain float64) allpass {
	if delaySamples < 1 {
		delaySamples = 1
	}
	return allpass{buffer: make([]float64, delaySamples), g: gain}
}

func (a *allpass) process(x float64) float64 {
	delayed := a.buffer[a.idx]
	y := -a.g*x + delayed
	a.buffer[a.idx] = x + a.g*y
	a.idx = (a.idx + 1) % len(a.buffer)
	return y
}

func (a *allpass) reset() {
	for i := range a.buffer {
		a.buffer[i] = 0
	}
	a.idx = 0
}

// ringDelay is a fixed-length sample delay backed by a circular buffer.
type ringDelay struct {
	buffer []float64
	idx    int
}

func newRingDelay(delaySamples int) ringDelay {
	if delaySamples < 1 {
		delaySamples = 1
	}
	return ringDelay{buffer: make([]float64, delaySamples)}
}

func (d *ringDelay) process(x float64) float64 {
	y := d.buffer[d.idx]
	d.buffer[d.idx] = x
	d.idx = (d.idx + 1) % len(d.buffer)
	return y
}

func (d *ringDelay) length() int { return len(d.buffer) }

func (d *ringDelay) reset() {
	for i := range d.buffer {
		d.buffer[i] = 0
	}
	d.idx = 0
}
