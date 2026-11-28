package keyreq

import "time"

// Config controls request suppression, retest backoff, and how buffer pressure
// affects the decision. Zero values are replaced with defaults, so Config{}
// is a useful policy.
type Config struct {
	// MinRequestInterval is the hard floor between any two PLI requests.
	MinRequestInterval time.Duration
	// InitialRetryDelay is the first retest delay after a request. It is never
	// shorter than MinRequestInterval.
	InitialRetryDelay time.Duration
	// MaxRetryDelay caps exponential retest backoff.
	MaxRetryDelay time.Duration
	// RetryBackoff multiplies the delay after each unsuccessful retest.
	RetryBackoff float64
	// BadFramesToRequest is the number of consecutive damaged frames needed to
	// request a keyframe when the damaged frames are not references.
	BadFramesToRequest int
	// LowBufferMargin lowers the consecutive-frame threshold by one.
	LowBufferMargin time.Duration
	// CriticalBufferMargin requests immediately for any damage and retests
	// at the minimum interval.
	CriticalBufferMargin time.Duration
	// DeepReferenceDepth makes retests more aggressive when the corrupted
	// reference is far from the last keyframe.
	DeepReferenceDepth int
	// HistoryLimit bounds frame and damage metadata retained by the
	// controller. It does not bound audit events.
	HistoryLimit int
}

func defaultConfig() Config {
	return Config{
		MinRequestInterval:   500 * time.Millisecond,
		InitialRetryDelay:    400 * time.Millisecond,
		MaxRetryDelay:        4 * time.Second,
		RetryBackoff:         2,
		BadFramesToRequest:   3,
		LowBufferMargin:      600 * time.Millisecond,
		CriticalBufferMargin: 150 * time.Millisecond,
		DeepReferenceDepth:   3,
		HistoryLimit:         2048,
	}
}

func (c Config) withDefaults() Config {
	d := defaultConfig()
	if c.MinRequestInterval <= 0 {
		c.MinRequestInterval = d.MinRequestInterval
	}
	if c.InitialRetryDelay <= 0 {
		c.InitialRetryDelay = d.InitialRetryDelay
	}
	if c.InitialRetryDelay < c.MinRequestInterval {
		c.InitialRetryDelay = c.MinRequestInterval
	}
	if c.MaxRetryDelay < c.InitialRetryDelay {
		c.MaxRetryDelay = max(c.InitialRetryDelay, d.MaxRetryDelay)
	}
	if c.RetryBackoff <= 1 {
		c.RetryBackoff = d.RetryBackoff
	}
	if c.BadFramesToRequest <= 0 {
		c.BadFramesToRequest = d.BadFramesToRequest
	}
	if c.LowBufferMargin <= 0 {
		c.LowBufferMargin = d.LowBufferMargin
	}
	if c.CriticalBufferMargin <= 0 {
		c.CriticalBufferMargin = d.CriticalBufferMargin
	}
	if c.CriticalBufferMargin > c.LowBufferMargin {
		c.CriticalBufferMargin = c.LowBufferMargin
	}
	if c.DeepReferenceDepth <= 0 {
		c.DeepReferenceDepth = d.DeepReferenceDepth
	}
	if c.HistoryLimit <= 0 {
		c.HistoryLimit = d.HistoryLimit
	}
	return c
}
