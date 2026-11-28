package keyreq

import (
	"sync"
	"time"
)

type frameMeta struct {
	depth int
}

type damageEpoch struct {
	firstAt         time.Duration
	firstFrameID    uint64
	lastFrameID     uint64
	requests        int
	maxBadFrames    int
	maxDepth        int
	lastMargin      time.Duration
	nextRetestAt    time.Duration
	referenceDamage bool
	propagation     bool
}

// Controller is safe for concurrent use. Its time base is supplied by the
// caller, which makes observed decisions and retests deterministic.
type Controller struct {
	mu sync.Mutex

	cfg          Config
	frames       map[uint64]frameMeta
	frameOrder   []uint64
	corrupt      map[uint64]int
	corruptOrder []uint64

	seen       bool
	lastAt     time.Duration
	badFrames  int
	active     bool
	epoch      damageEpoch
	events     []Event
	hasRequest bool
	lastReqAt  time.Duration
}

// New creates a controller. Zero-valued configuration fields use defaults.
func New(cfg Config) *Controller {
	return &Controller{
		cfg:     cfg.withDefaults(),
		frames:  make(map[uint64]frameMeta),
		corrupt: make(map[uint64]int),
	}
}

// NewController is an alias for New.
func NewController(cfg Config) *Controller {
	return New(cfg)
}

// Observe processes one decoded frame and returns whether a keyframe request is
// due. Repeated corrupt packets/frames in the same damage epoch are suppressed
// by MinRequestInterval and by the retest schedule.
func (c *Controller) Observe(frame Frame) Decision {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.normalizeTime(frame.At)
	margin := nonNegative(frame.BufferMargin)
	depth := c.depthFor(frame)

	if frame.Keyframe && !frame.Corrupt {
		c.recover(frame, now)
		c.storeFrame(frame.ID, 0)
		return Decision{}
	}

	propagated := false
	if !frame.Keyframe {
		for _, ref := range frame.References {
			if _, ok := c.corrupt[ref]; ok {
				propagated = true
				break
			}
		}
	}

	damaged := frame.Corrupt || propagated
	if damaged {
		c.badFrames++
		c.storeCorruptFrame(frame.ID, depth)
		if !c.active {
			c.active = true
			c.epoch = damageEpoch{
				firstAt:      now,
				firstFrameID: frame.ID,
			}
		}
		c.epoch.lastFrameID = frame.ID
		c.epoch.lastMargin = margin
		c.epoch.maxBadFrames = max(c.epoch.maxBadFrames, c.badFrames)
		c.epoch.maxDepth = max(c.epoch.maxDepth, depth)
		c.epoch.referenceDamage = c.epoch.referenceDamage ||
			(frame.Corrupt && frame.IsReference)
		c.epoch.propagation = c.epoch.propagation || propagated
	} else {
		c.badFrames = 0
		c.storeFrame(frame.ID, depth)
		if _, ok := c.corrupt[frame.ID]; ok {
			delete(c.corrupt, frame.ID)
		}
	}

	c.trimMetadata()
	return c.decide(now, margin)
}

// Tick advances time without a new frame. It is used to retest a still
// unresolved stream even when no more decodable frames arrive. bufferMargin is
// the current playback headroom; pass a negative value only to keep the last
// known margin.
func (c *Controller) Tick(now time.Duration, bufferMargin time.Duration) Decision {
	c.mu.Lock()
	defer c.mu.Unlock()

	now = c.normalizeTime(now)
	margin := c.epoch.lastMargin
	if bufferMargin >= 0 {
		margin = bufferMargin
		c.epoch.lastMargin = margin
	}
	return c.decide(now, margin)
}

func (c *Controller) recover(frame Frame, now time.Duration) {
	if c.active {
		c.events = append(c.events, Event{
			Kind:           EventRecovery,
			At:             now,
			FrameID:        frame.ID,
			BadFrames:      c.epoch.maxBadFrames,
			ReferenceDepth: c.epoch.maxDepth,
			BufferMargin:   nonNegative(frame.BufferMargin),
			Outage:         now - c.epoch.firstAt,
			Requests:       c.epoch.requests,
		})
	}
	c.active = false
	c.epoch = damageEpoch{}
	c.badFrames = 0
	clear(c.frames)
	clear(c.corrupt)
	c.frameOrder = c.frameOrder[:0]
	c.corruptOrder = c.corruptOrder[:0]
}

func (c *Controller) depthFor(frame Frame) int {
	if frame.Keyframe {
		return 0
	}
	depth := 0
	for _, ref := range frame.References {
		if ref == frame.ID {
			continue
		}
		if meta, ok := c.frames[ref]; ok && meta.depth > depth {
			depth = meta.depth
		}
	}
	return depth + 1
}

func (c *Controller) storeFrame(id uint64, depth int) {
	if _, exists := c.frames[id]; !exists {
		c.frameOrder = append(c.frameOrder, id)
	}
	c.frames[id] = frameMeta{depth: depth}
}

func (c *Controller) storeCorruptFrame(id uint64, depth int) {
	c.storeFrame(id, depth)
	if _, exists := c.corrupt[id]; !exists {
		c.corruptOrder = append(c.corruptOrder, id)
	}
	c.corrupt[id] = depth
}

func (c *Controller) trimMetadata() {
	for len(c.frameOrder) > c.cfg.HistoryLimit {
		id := c.frameOrder[0]
		c.frameOrder = c.frameOrder[1:]
		delete(c.frames, id)
	}
	for len(c.corruptOrder) > c.cfg.HistoryLimit {
		id := c.corruptOrder[0]
		c.corruptOrder = c.corruptOrder[1:]
		delete(c.corrupt, id)
	}
}

func (c *Controller) normalizeTime(now time.Duration) time.Duration {
	if !c.seen || now >= c.lastAt {
		c.seen = true
		c.lastAt = now
		return now
	}
	return c.lastAt
}

func nonNegative(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	return d
}

func (c *Controller) decide(now, margin time.Duration) Decision {
	if !c.active {
		return Decision{}
	}

	if c.epoch.requests == 0 {
		reasons, trigger := c.initialTrigger(margin)
		if !trigger {
			return Decision{}
		}
		if remaining := c.requestSuppression(now); remaining > 0 {
			return Decision{Reasons: reasons, RetryIn: remaining}
		}
		return c.emit(now, margin, reasons, false)
	}

	if now < c.epoch.nextRetestAt {
		return Decision{RetryIn: c.epoch.nextRetestAt - now}
	}
	if remaining := c.requestSuppression(now); remaining > 0 {
		return Decision{Reasons: []Reason{ReasonRetestTimeout}, RetryIn: remaining}
	}
	reasons := []Reason{ReasonRetestTimeout}
	if margin <= c.cfg.LowBufferMargin {
		reasons = append(reasons, ReasonBufferPressure)
	}
	return c.emit(now, margin, reasons, true)
}

func (c *Controller) initialTrigger(margin time.Duration) ([]Reason, bool) {
	reasons := make([]Reason, 0, 4)
	trigger := false
	if c.epoch.referenceDamage {
		reasons = append(reasons, ReasonReferenceDamage)
		trigger = true
	}
	if c.epoch.propagation {
		reasons = append(reasons, ReasonPropagation)
		trigger = true
	}

	threshold := c.cfg.BadFramesToRequest
	if margin <= c.cfg.LowBufferMargin && threshold > 1 {
		threshold--
	}
	if c.badFrames >= threshold {
		reasons = append(reasons, ReasonConsecutiveDamage)
		trigger = true
	}
	if margin <= c.cfg.CriticalBufferMargin {
		reasons = append(reasons, ReasonBufferPressure)
		trigger = true
	} else if margin <= c.cfg.LowBufferMargin {
		reasons = append(reasons, ReasonBufferPressure)
	}
	return reasons, trigger
}

func (c *Controller) requestSuppression(now time.Duration) time.Duration {
	if !c.hasRequest {
		return 0
	}
	next := c.lastReqAt + c.cfg.MinRequestInterval
	if now >= next {
		return 0
	}
	return next - now
}

func (c *Controller) emit(now, margin time.Duration, reasons []Reason, retest bool) Decision {
	action := ActionRequest
	if retest {
		action = ActionRetest
	}
	c.epoch.requests++
	delay := c.retryDelay(c.epoch.requests, margin, c.epoch.maxDepth)
	c.epoch.lastMargin = margin
	c.epoch.nextRetestAt = now + delay
	c.hasRequest = true
	c.lastReqAt = now

	eventReasons := append([]Reason(nil), reasons...)
	c.events = append(c.events, Event{
		Kind:           EventRequest,
		At:             now,
		FrameID:        c.epoch.lastFrameID,
		Attempt:        c.epoch.requests,
		Reasons:        eventReasons,
		BadFrames:      c.epoch.maxBadFrames,
		ReferenceDepth: c.epoch.maxDepth,
		BufferMargin:   margin,
		RetestAfter:    delay,
	})
	return Decision{
		Action:  action,
		Reasons: append([]Reason(nil), reasons...),
		RetryIn: delay,
	}
}

func (c *Controller) retryDelay(attempt int, margin time.Duration, depth int) time.Duration {
	delay := c.cfg.InitialRetryDelay
	for i := 1; i < attempt; i++ {
		if delay >= c.cfg.MaxRetryDelay {
			delay = c.cfg.MaxRetryDelay
			break
		}
		scaled := time.Duration(float64(delay) * c.cfg.RetryBackoff)
		if scaled <= delay || scaled > c.cfg.MaxRetryDelay {
			delay = c.cfg.MaxRetryDelay
			break
		}
		delay = scaled
	}

	if margin <= c.cfg.CriticalBufferMargin {
		delay = c.cfg.MinRequestInterval
	} else if margin <= c.cfg.LowBufferMargin {
		cap := max(c.cfg.MinRequestInterval, c.cfg.LowBufferMargin)
		delay = min(delay, cap)
	}
	if depth >= c.cfg.DeepReferenceDepth {
		delay /= 2
	}
	delay = max(delay, c.cfg.MinRequestInterval)
	delay = min(delay, c.cfg.MaxRetryDelay)
	return delay
}

// Events returns a copy of all request and recovery audit records in order.
func (c *Controller) Events() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()

	events := make([]Event, len(c.events))
	for i, event := range c.events {
		events[i] = event
		events[i].Reasons = append([]Reason(nil), event.Reasons...)
	}
	return events
}

// Pending returns the current unresolved damage epoch, if any.
func (c *Controller) Pending() Pending {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.active {
		return Pending{}
	}
	return Pending{
		Active:       true,
		FirstAt:      c.epoch.firstAt,
		FirstFrameID: c.epoch.firstFrameID,
		Requests:     c.epoch.requests,
		NextRetestAt: c.epoch.nextRetestAt,
	}
}

// Config returns the effective policy after defaults have been applied.
func (c *Controller) Config() Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}
