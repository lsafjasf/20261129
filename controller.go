// Package jitterbuf implements a hysteretic playout-buffer controller for
// packetized audio. It is deliberately independent of a codec, an audio
// device, and a network stack.
package jitterbuf

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

// Action describes the target-depth transition produced by Observe.
type Action uint8

const (
	// ActionHold keeps the target depth unchanged.
	ActionHold Action = iota
	// ActionExpand increases the target depth.
	ActionExpand
	// ActionContract decreases the target depth.
	ActionContract
)

func (a Action) String() string {
	switch a {
	case ActionExpand:
		return "expand"
	case ActionContract:
		return "contract"
	default:
		return "hold"
	}
}

// Config uses sample counts for all media-time quantities. A change is always
// an integer number of FrameSamples so that it can be applied at a frame
// boundary without resampling or time stretching.
type Config struct {
	SampleRate   int
	FrameSamples int64

	BaselineSamples int64
	MinSamples      int64
	MaxSamples      int64

	// JitterWindow controls how long an arrival-interval deviation contributes
	// to the p95 jitter estimate.
	JitterWindow time.Duration
	// LossWindow controls the loss-rate and deadline-miss windows.
	LossWindow time.Duration

	// JitterMultiplier is applied to the p95 interval deviation. A value above
	// one leaves headroom for a delay spike that is worse than the recent p95.
	JitterMultiplier float64

	// UpBand and DownBand form the hysteresis dead band around the current
	// target. The defaults are symmetric in depth; the much longer HealthyFor
	// and DownCooldown windows provide the temporal asymmetry.
	UpBandSamples   int64
	DownBandSamples int64

	// UpConfirm is short: a sustained shortfall should be corrected quickly
	// after a single successful confirmation. HealthyFor and DownCooldown are
	// long so that recovered network conditions cannot immediately trigger an
	// expansion/contraction cycle.
	UpConfirm    time.Duration
	HealthyFor   time.Duration
	UpCooldown   time.Duration
	DownCooldown time.Duration

	MaxUpStepSamples   int64
	MaxDownStepSamples int64

	// DeadlineGuard is the headroom below which arrival is considered urgent.
	DeadlineGuard time.Duration
	// MaxLossBoostSamples and MaxDeadlineBoostSamples cap the temporary
	// resilience added while loss or late packets are observed.
	MaxLossBoostSamples     int64
	MaxDeadlineBoostSamples int64
	LossRateThreshold       float64

	// DrainBand and DrainCooldown control removal of excess *actual* queue
	// depth. Draining never changes the target and is only allowed while the
	// network is healthy.
	DrainBandSamples    int64
	DrainCooldown       time.Duration
	MaxDrainStepSamples int64
	DrainHold           time.Duration

	// CrossfadeSamples is reported with a drain decision. The caller should
	// apply a crossfade at the splice point; it must never be used to resample
	// the whole stream.
	CrossfadeSamples int64

	// MinJitterSamples is an optional floor for the p95 jitter estimate.
	MinJitterSamples int64
}

// DefaultConfig returns conservative 48 kHz mono defaults. FrameSamples is
// normally one encoded packet (20 ms by default).
func DefaultConfig(sampleRate int, frameSamples int64) Config {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	if frameSamples <= 0 {
		frameSamples = SamplesAt(sampleRate, 20*time.Millisecond)
	}
	return Config{
		SampleRate:              sampleRate,
		FrameSamples:            frameSamples,
		BaselineSamples:         2 * frameSamples,
		MinSamples:              frameSamples,
		MaxSamples:              10 * frameSamples,
		JitterWindow:            2 * time.Second,
		LossWindow:              2 * time.Second,
		JitterMultiplier:        1.5,
		UpBandSamples:           frameSamples,
		DownBandSamples:         frameSamples,
		UpConfirm:               40 * time.Millisecond,
		HealthyFor:              600 * time.Millisecond,
		UpCooldown:              100 * time.Millisecond,
		DownCooldown:            250 * time.Millisecond,
		MaxUpStepSamples:        2 * frameSamples,
		MaxDownStepSamples:      frameSamples,
		DeadlineGuard:           5 * time.Millisecond,
		MaxLossBoostSamples:     3 * frameSamples,
		MaxDeadlineBoostSamples: 3 * frameSamples,
		LossRateThreshold:       0.02,
		DrainBandSamples:        2 * frameSamples,
		DrainCooldown:           200 * time.Millisecond,
		MaxDrainStepSamples:     frameSamples,
		DrainHold:               120 * time.Millisecond,
		CrossfadeSamples:        SamplesAt(sampleRate, 5*time.Millisecond),
		MinJitterSamples:        0,
	}
}

// SamplesAt converts a duration to an integer sample count.
func SamplesAt(sampleRate int, d time.Duration) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return int64(math.Round(float64(d) * float64(sampleRate) / float64(time.Second)))
}

// DurationOf converts an integer sample count to a media duration.
func DurationOf(sampleRate int, samples int64) time.Duration {
	if sampleRate <= 0 {
		return 0
	}
	return time.Duration(float64(samples) * float64(time.Second) / float64(sampleRate))
}

// Observation is delivered once for each newly received packet. BufferedSamples
// means playable media queued immediately after that packet was enqueued; it
// excludes the packet currently being rendered.
type Observation struct {
	// Seq must increase monotonically for new packet arrivals. Gaps are
	// treated as loss. Duplicate or reordered packets are ignored by the
	// controller after they have been enqueued.
	Seq uint64
	// Arrival is the receive timestamp.
	Arrival time.Time
	// MediaStartSamples is the packet's media timestamp in samples.
	MediaStartSamples int64
	// Deadline is the latest time at which the packet can be decoded and
	// placed before the playhead without an underrun.
	Deadline time.Time
	// BufferedSamples is the current playable queue depth, after enqueue.
	BufferedSamples int64
}

// Decision is the controller output. TargetDeltaSamples is a scheduling
// change; ShedSamples is an instruction for the renderer to remove already
// queued audio at a frame boundary.
type Decision struct {
	At time.Time

	Action             Action
	OldTargetSamples   int64
	TargetSamples      int64
	TargetDeltaSamples int64

	BufferedSamples  int64
	ExcessSamples    int64
	ShedSamples      int64
	CrossfadeSamples int64

	JitterP95Samples int64
	LossRate         float64
	DeadlineMisses   int
	Healthy          bool
	Reason           string
}

var errBadConfig = errors.New("jitterbuf: invalid config")

// Controller is a single-owner, event-driven state machine. It is not safe for
// concurrent use; feed one stream to one Controller.
type Controller struct {
	cfg    Config
	target int64

	haveLast    bool
	lastSeq     uint64
	lastArrival time.Time
	lastMedia   int64

	jitter    []timedSamples
	losses    []lossTick
	deadlines []deadlineTick

	healthySince time.Time
	upSince      time.Time
	downSince    time.Time
	drainSince   time.Time
	lastChange   time.Time
	lastShed     time.Time

	lastJitterP95 int64
	lastLossRate  float64
	lastMisses    int
}

type timedSamples struct {
	at    time.Time
	value int64
}

type lossTick struct {
	at       time.Time
	lost     int
	received int
}

type deadlineTick struct {
	at   time.Time
	late int
}

// New returns a controller using DefaultConfig.
func New(sampleRate int, frameSamples int64) *Controller {
	c, err := NewWithConfig(DefaultConfig(sampleRate, frameSamples))
	if err != nil {
		panic(err)
	}
	return c
}

// NewWithConfig validates cfg and starts the target at the baseline depth.
func NewWithConfig(cfg Config) (*Controller, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	return &Controller{
		cfg:    cfg,
		target: cfg.BaselineSamples,
	}, nil
}

func validateConfig(cfg Config) error {
	if cfg.SampleRate <= 0 || cfg.FrameSamples <= 0 {
		return fmtErrorf("sample rate and frame samples must be positive")
	}
	if !aligned(cfg.FrameSamples, cfg.BaselineSamples) ||
		!aligned(cfg.FrameSamples, cfg.MinSamples) ||
		!aligned(cfg.FrameSamples, cfg.MaxSamples) {
		return fmtErrorf("baseline, min, and max must be frame aligned")
	}
	if cfg.MinSamples <= 0 || cfg.BaselineSamples < cfg.MinSamples ||
		cfg.MaxSamples < cfg.BaselineSamples {
		return fmtErrorf("must satisfy 0 < min <= baseline <= max")
	}
	if cfg.JitterWindow <= 0 || cfg.LossWindow <= 0 {
		return fmtErrorf("jitter and loss windows must be positive")
	}
	if cfg.JitterMultiplier <= 0 {
		return fmtErrorf("jitter multiplier must be positive")
	}
	if cfg.UpBandSamples < 0 || cfg.DownBandSamples < 0 {
		return fmtErrorf("hysteresis bands must not be negative")
	}
	if cfg.UpConfirm < 0 || cfg.HealthyFor < 0 ||
		cfg.UpCooldown < 0 || cfg.DownCooldown < 0 {
		return fmtErrorf("confirmation and cooldown durations must not be negative")
	}
	if !aligned(cfg.FrameSamples, cfg.MaxUpStepSamples) ||
		!aligned(cfg.FrameSamples, cfg.MaxDownStepSamples) ||
		!aligned(cfg.FrameSamples, cfg.MaxDrainStepSamples) {
		return fmtErrorf("step sizes must be frame aligned")
	}
	if cfg.MaxUpStepSamples <= 0 || cfg.MaxDownStepSamples <= 0 ||
		cfg.MaxDrainStepSamples <= 0 {
		return fmtErrorf("step sizes must be positive")
	}
	if cfg.DeadlineGuard < 0 || cfg.MaxLossBoostSamples < 0 ||
		cfg.MaxDeadlineBoostSamples < 0 {
		return fmtErrorf("deadline guard and boosts must not be negative")
	}
	if !aligned(cfg.FrameSamples, cfg.MaxLossBoostSamples) ||
		!aligned(cfg.FrameSamples, cfg.MaxDeadlineBoostSamples) {
		return fmtErrorf("loss and deadline boost caps must be frame aligned")
	}
	if cfg.LossRateThreshold < 0 || cfg.LossRateThreshold > 1 {
		return fmtErrorf("loss-rate threshold must be in [0,1]")
	}
	if cfg.DrainBandSamples < 0 || cfg.DrainCooldown < 0 || cfg.DrainHold < 0 {
		return fmtErrorf("drain settings must not be negative")
	}
	if cfg.CrossfadeSamples < 0 || cfg.CrossfadeSamples > cfg.FrameSamples {
		return fmtErrorf("crossfade must be in [0, frame samples]")
	}
	return nil
}

func fmtErrorf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errBadConfig, fmt.Sprintf(format, args...))
}

func aligned(frame, value int64) bool {
	return frame > 0 && value%frame == 0
}

// Observe advances the controller with one packet arrival. The returned
// decision always contains the current target. Target transitions are whole
// frame steps; ShedSamples, when non-zero, is also whole-frame and paired with
// a crossfade instruction.
func (c *Controller) Observe(o Observation) Decision {
	d := Decision{
		At:               o.Arrival,
		Action:           ActionHold,
		OldTargetSamples: c.target,
		TargetSamples:    c.target,
		BufferedSamples:  o.BufferedSamples,
	}
	if o.Arrival.IsZero() {
		d.Reason = "missing arrival timestamp"
		return d
	}

	if !c.haveLast {
		c.haveLast = true
		c.lastSeq = o.Seq
		c.lastArrival = o.Arrival
		c.lastMedia = o.MediaStartSamples
		c.losses = append(c.losses, lossTick{at: o.Arrival, received: 1})
	} else if o.Seq <= c.lastSeq {
		// Duplicates and reordered packets still update the caller's decoded
		// queue, but must not teach the controller about a "new" arrival.
		d.JitterP95Samples = c.lastJitterP95
		d.LossRate = c.lastLossRate
		d.DeadlineMisses = c.lastMisses
		d.Healthy = !c.healthySince.IsZero() &&
			o.Arrival.Sub(c.healthySince) >= c.cfg.HealthyFor
		c.applyDrain(o.Arrival, d.Healthy, o.BufferedSamples, &d)
		d.TargetSamples = c.target
		d.TargetDeltaSamples = d.TargetSamples - d.OldTargetSamples
		d.ExcessSamples = o.BufferedSamples - c.target
		d.Reason = "duplicate or reordered arrival ignored"
		return d
	} else {
		gap := 0
		if o.Seq > c.lastSeq+1 {
			gap = int(o.Seq - c.lastSeq - 1)
		}
		arrivalDelta := o.Arrival.Sub(c.lastArrival)
		mediaDelta := DurationOf(c.cfg.SampleRate, o.MediaStartSamples-c.lastMedia)
		deviation := arrivalDelta - mediaDelta
		c.jitter = append(c.jitter, timedSamples{
			at:    o.Arrival,
			value: absDurationSamples(c.cfg.SampleRate, deviation),
		})
		c.losses = append(c.losses, lossTick{
			at:       o.Arrival,
			lost:     gap,
			received: 1,
		})
		c.lastSeq = o.Seq
		c.lastArrival = o.Arrival
		c.lastMedia = o.MediaStartSamples
	}

	headroom := o.Deadline.Sub(o.Arrival)
	late := headroom < 0
	pressure := late || headroom < c.cfg.DeadlineGuard
	lateCount := 0
	if late {
		lateCount = 1
	}
	c.deadlines = append(c.deadlines, deadlineTick{at: o.Arrival, late: lateCount})

	c.trim(o.Arrival)
	jitterP95 := c.jitterP95()
	lossRate := c.lossStats()
	misses := c.deadlineMisses()

	stress := pressure || misses > 0 || lossRate > c.cfg.LossRateThreshold
	if stress {
		c.healthySince = time.Time{}
		c.downSince = time.Time{}
	} else if c.healthySince.IsZero() {
		c.healthySince = o.Arrival
	}
	healthy := !c.healthySince.IsZero() &&
		o.Arrival.Sub(c.healthySince) >= c.cfg.HealthyFor

	steadyNeed := c.steadyNeed(jitterP95)
	stressNeed := steadyNeed + c.lossBoost(lossRate) + c.deadlineBoost(headroom, pressure)
	steadyNeed = clampFrame(c.cfg, steadyNeed)
	stressNeed = clampFrame(c.cfg, stressNeed)

	c.lastJitterP95 = jitterP95
	c.lastLossRate = lossRate
	c.lastMisses = misses

	d.JitterP95Samples = jitterP95
	d.LossRate = lossRate
	d.DeadlineMisses = misses
	d.Healthy = healthy

	c.applyUp(o.Arrival, pressure, stressNeed, &d)
	c.applyDown(o.Arrival, healthy, steadyNeed, &d)
	c.applyDrain(o.Arrival, healthy, o.BufferedSamples, &d)

	d.TargetSamples = c.target
	d.TargetDeltaSamples = d.TargetSamples - d.OldTargetSamples
	d.ExcessSamples = o.BufferedSamples - c.target
	if d.Reason == "" {
		d.Reason = c.reason(d)
	}
	return d
}

// Snapshot returns the current target and the most recent statistics without
// consuming an observation.
func (c *Controller) Snapshot() (target int64, jitterP95 int64, lossRate float64) {
	return c.target, c.lastJitterP95, c.lastLossRate
}

func (c *Controller) applyUp(at time.Time, urgent bool, stressNeed int64, d *Decision) {
	threshold := c.target + c.cfg.UpBandSamples
	if stressNeed < threshold {
		c.upSince = time.Time{}
		return
	}
	if c.upSince.IsZero() {
		c.upSince = at
	}
	if !urgent && at.Sub(c.upSince) < c.cfg.UpConfirm {
		return
	}
	if !elapsed(c.lastChange, at, c.cfg.UpCooldown) {
		return
	}
	step := min64(c.cfg.MaxUpStepSamples, stressNeed-c.target)
	if step <= 0 {
		return
	}
	c.target += step
	c.lastChange = at
	c.downSince = time.Time{}
	d.Action = ActionExpand
	d.Reason = "sustained jitter/loss/deadline shortfall"
}

func (c *Controller) applyDown(at time.Time, healthy bool, steadyNeed int64, d *Decision) {
	if !healthy || c.target <= c.cfg.MinSamples {
		c.downSince = time.Time{}
		return
	}
	threshold := c.target - c.cfg.DownBandSamples
	if steadyNeed > threshold {
		c.downSince = time.Time{}
		return
	}
	if c.downSince.IsZero() {
		c.downSince = at
	}
	if at.Sub(c.downSince) < c.cfg.DownCooldown ||
		!elapsed(c.lastChange, at, c.cfg.DownCooldown) {
		return
	}
	step := min64(c.cfg.MaxDownStepSamples, c.target-steadyNeed)
	if step <= 0 {
		return
	}
	c.target -= step
	c.lastChange = at
	d.Action = ActionContract
	d.Reason = "healthy window; latency draining toward steady demand"
}

func (c *Controller) applyDrain(at time.Time, healthy bool, buffered int64, d *Decision) {
	excess := buffered - c.target
	if !healthy || excess <= c.cfg.DrainBandSamples {
		c.drainSince = time.Time{}
		return
	}
	if c.drainSince.IsZero() {
		c.drainSince = at
	}
	if d.Action != ActionHold ||
		at.Sub(c.drainSince) < c.cfg.DrainHold ||
		!elapsed(c.lastShed, at, c.cfg.DrainCooldown) {
		return
	}
	drop := roundDownFrame(c.cfg.FrameSamples, excess)
	if drop <= 0 {
		return
	}
	drop = min64(drop, c.cfg.MaxDrainStepSamples)
	d.ShedSamples = drop
	d.CrossfadeSamples = min64(c.cfg.CrossfadeSamples, drop)
	c.lastShed = at
	d.Reason = "healthy: remove excess queued audio at frame boundary"
}

func (c *Controller) trim(at time.Time) {
	jitterCutoff := at.Add(-c.cfg.JitterWindow)
	for len(c.jitter) > 0 && c.jitter[0].at.Before(jitterCutoff) {
		c.jitter = c.jitter[1:]
	}
	lossCutoff := at.Add(-c.cfg.LossWindow)
	for len(c.losses) > 0 && c.losses[0].at.Before(lossCutoff) {
		c.losses = c.losses[1:]
	}
	for len(c.deadlines) > 0 && c.deadlines[0].at.Before(lossCutoff) {
		c.deadlines = c.deadlines[1:]
	}
}

func (c *Controller) jitterP95() int64 {
	n := len(c.jitter)
	if n == 0 {
		return 0
	}
	values := make([]int64, n)
	for i, point := range c.jitter {
		values[i] = point.value
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	index := int(math.Ceil(0.95*float64(n))) - 1
	if index < 0 {
		index = 0
	}
	if index >= n {
		index = n - 1
	}
	return values[index]
}

func (c *Controller) lossStats() float64 {
	lost, received := 0, 0
	for _, tick := range c.losses {
		lost += tick.lost
		received += tick.received
	}
	denom := lost + received
	if denom == 0 {
		return 0
	}
	return float64(lost) / float64(denom)
}

func (c *Controller) deadlineMisses() int {
	misses := 0
	for _, tick := range c.deadlines {
		misses += tick.late
	}
	return misses
}

func (c *Controller) steadyNeed(jitterP95 int64) int64 {
	if jitterP95 < c.cfg.MinJitterSamples {
		jitterP95 = c.cfg.MinJitterSamples
	}
	reserve := roundUpFrame(
		c.cfg.FrameSamples,
		int64(math.Ceil(float64(jitterP95)*c.cfg.JitterMultiplier)),
	)
	return clampFrame(c.cfg, c.cfg.BaselineSamples+reserve)
}

func (c *Controller) lossBoost(lossRate float64) int64 {
	if lossRate <= c.cfg.LossRateThreshold || c.cfg.MaxLossBoostSamples == 0 {
		return 0
	}
	// Ten percent loss contributes roughly one packet of extra margin. The
	// cap prevents a lossy but otherwise low-latency path from becoming a
	// permanently huge buffer.
	frames := int64(math.Ceil(lossRate * 10))
	boost := roundUpFrame(c.cfg.FrameSamples, frames*c.cfg.FrameSamples)
	return min64(boost, c.cfg.MaxLossBoostSamples)
}

func (c *Controller) deadlineBoost(headroom time.Duration, pressure bool) int64 {
	if !pressure || c.cfg.MaxDeadlineBoostSamples == 0 {
		return 0
	}
	lateSamples := int64(0)
	if headroom < 0 {
		lateSamples = absDurationSamples(c.cfg.SampleRate, headroom)
	}
	boost := SamplesAt(c.cfg.SampleRate, c.cfg.DeadlineGuard) + lateSamples
	if boost < c.cfg.FrameSamples {
		boost = c.cfg.FrameSamples
	}
	boost = roundUpFrame(c.cfg.FrameSamples, boost)
	return min64(boost, c.cfg.MaxDeadlineBoostSamples)
}

func (c *Controller) reason(d Decision) string {
	switch {
	case d.Action != ActionHold || d.ShedSamples > 0:
		return d.Reason
	case d.DeadlineMisses > 0:
		return "deadline pressure; waiting for confirmation or cooldown"
	case d.LossRate > c.cfg.LossRateThreshold:
		return "loss above threshold; waiting for confirmation or cooldown"
	case d.Healthy:
		return "healthy; within hysteresis band"
	case d.JitterP95Samples > 0:
		return "jitter inside hysteresis band; building healthy window"
	default:
		return "steady"
	}
}

func clampFrame(cfg Config, value int64) int64 {
	if value < cfg.MinSamples {
		return cfg.MinSamples
	}
	if value > cfg.MaxSamples {
		return cfg.MaxSamples
	}
	return roundUpFrame(cfg.FrameSamples, value)
}

func roundUpFrame(frame, value int64) int64 {
	if frame <= 0 || value <= 0 {
		return 0
	}
	return ((value + frame - 1) / frame) * frame
}

func roundDownFrame(frame, value int64) int64 {
	if frame <= 0 || value <= 0 {
		return 0
	}
	return (value / frame) * frame
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func absDurationSamples(sampleRate int, d time.Duration) int64 {
	if d < 0 {
		d = -d
	}
	return SamplesAt(sampleRate, d)
}

func elapsed(last, at time.Time, d time.Duration) bool {
	return last.IsZero() || at.Sub(last) >= d
}
