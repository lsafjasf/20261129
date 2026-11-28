package clearkey

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrSampleNotFound   = errors.New("clearkey: sample not found")
	ErrSampleExists     = errors.New("clearkey: sample already exists")
	ErrSampleNotStarted = errors.New("clearkey: sample license not started")
	ErrSampleExpired    = errors.New("clearkey: sample license expired")
	ErrSampleMismatch   = errors.New("clearkey: sample outside license validity")
)

const (
	ReasonSampleNotStarted LicenseReason = "sample_not_started"
	ReasonSampleExpired    LicenseReason = "sample_expired"
)

// CachedSample is encrypted sample data plus the license window under which it
// was stored. ValidFrom and ValidUntil default to the license boundaries when
// Put is called.
type CachedSample struct {
	ID         string
	LicenseID  string
	KeyID      string
	ValidFrom  time.Time
	ValidUntil time.Time
	Data       []byte

	license License
}

// SampleDecision is the per-sample result. Its Effective, State and anomaly
// fields come from the trusted clock used for this individual lookup.
type SampleDecision struct {
	LicenseDecision
	SampleID   string
	ValidFrom  time.Time
	ValidUntil time.Time
}

// SampleCache stores samples with a license snapshot per sample. It cannot use
// a newer session license to revive a sample cached under an expired license.
type SampleCache struct {
	mu      sync.RWMutex
	clock   Clock
	policy  ValidationPolicy
	samples map[string]CachedSample
}

// NewSampleCache creates a cache backed by a trusted clock.
func NewSampleCache(clock Clock, policy ValidationPolicy) (*SampleCache, error) {
	if clock == nil {
		return nil, fmt.Errorf("%w: nil cache clock", ErrInvalidClock)
	}
	if err := policy.validate(); err != nil {
		return nil, err
	}
	return &SampleCache{
		clock:   clock,
		policy:  policy,
		samples: make(map[string]CachedSample),
	}, nil
}

// Put stores a sample. The sample is permanently bound to license; later calls
// to SessionManager.Renew cannot rebind it.
func (c *SampleCache) Put(license License, sample CachedSample) error {
	if c == nil {
		return fmt.Errorf("%w: nil sample cache", ErrSampleNotFound)
	}
	if err := license.Validate(); err != nil {
		return err
	}
	if sample.ID == "" {
		return fmt.Errorf("%w: missing sample id", ErrSampleMismatch)
	}
	if sample.LicenseID == "" {
		sample.LicenseID = license.ID
	}
	if sample.LicenseID != license.ID {
		return fmt.Errorf("%w: license id %q does not match %q",
			ErrSampleMismatch, sample.LicenseID, license.ID)
	}
	if sample.ValidFrom.IsZero() {
		sample.ValidFrom = license.StartsAt
	}
	if sample.ValidUntil.IsZero() {
		sample.ValidUntil = license.ExpiresAt
	}
	if sample.ValidFrom.Before(license.StartsAt) ||
		sample.ValidUntil.After(license.ExpiresAt) ||
		!sample.ValidUntil.After(sample.ValidFrom) {
		return fmt.Errorf("%w: sample window [%s, %s] outside [%s, %s]",
			ErrSampleMismatch,
			sample.ValidFrom.Format(time.RFC3339Nano),
			sample.ValidUntil.Format(time.RFC3339Nano),
			license.StartsAt.Format(time.RFC3339Nano),
			license.ExpiresAt.Format(time.RFC3339Nano))
	}
	if sample.KeyID != "" {
		if _, ok := license.Key(sample.KeyID); !ok {
			return fmt.Errorf("%w: key %q not present in license", ErrInvalidLicense, sample.KeyID)
		}
	}

	sample.Data = append([]byte(nil), sample.Data...)
	sample.license = cloneLicense(license)

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.samples[sample.ID]; exists {
		return fmt.Errorf("%w: %s", ErrSampleExists, sample.ID)
	}
	c.samples[sample.ID] = sample
	return nil
}

// Get returns sample data only if this sample's own license and validity window
// allow access at the current trusted time.
func (c *SampleCache) Get(sampleID string) (CachedSample, error) {
	sample, decision, err := c.Inspect(sampleID)
	if err != nil {
		return CachedSample{}, err
	}
	if !decision.Allowed {
		return CachedSample{}, decisionError(decision)
	}
	return cloneSample(sample), nil
}

// Inspect evaluates a sample without exposing its data. It is useful for
// diagnostics that need to distinguish clock anomalies from renewal.
func (c *SampleCache) Inspect(sampleID string) (CachedSample, SampleDecision, error) {
	if c == nil {
		return CachedSample{}, SampleDecision{}, fmt.Errorf("%w: nil sample cache", ErrSampleNotFound)
	}
	c.mu.RLock()
	sample, exists := c.samples[sampleID]
	if exists {
		sample = cloneSample(sample)
	}
	c.mu.RUnlock()
	if !exists {
		return CachedSample{}, SampleDecision{}, fmt.Errorf("%w: %s", ErrSampleNotFound, sampleID)
	}

	reading := c.clock.Now()
	licenseDecision, err := EvaluateLicense(sample.license, reading, c.policy)
	if err != nil {
		return CachedSample{}, SampleDecision{}, err
	}
	decision := SampleDecision{
		LicenseDecision: licenseDecision,
		SampleID:        sample.ID,
		ValidFrom:       sample.ValidFrom,
		ValidUntil:      sample.ValidUntil,
	}
	if !decision.Allowed {
		return sample, decision, nil
	}
	if reading.Effective.Before(sample.ValidFrom) {
		decision.Allowed = false
		decision.Reason = ReasonSampleNotStarted
		return sample, decision, nil
	}
	if reading.Effective.After(sample.ValidUntil) {
		graceCoversSample := licenseDecision.InGrace &&
			sample.ValidUntil.Equal(sample.license.ExpiresAt)
		if !graceCoversSample {
			decision.Allowed = false
			decision.InGrace = false
			decision.Reason = ReasonSampleExpired
			return sample, decision, nil
		}
	}
	return sample, decision, nil
}

// Delete removes a cached sample.
func (c *SampleCache) Delete(sampleID string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.samples[sampleID]; !exists {
		return false
	}
	delete(c.samples, sampleID)
	return true
}

// Len returns the number of cached samples.
func (c *SampleCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.samples)
}

func cloneSample(sample CachedSample) CachedSample {
	out := sample
	out.Data = append([]byte(nil), sample.Data...)
	out.license = cloneLicense(sample.license)
	return out
}

func decisionError(decision SampleDecision) error {
	var base error
	switch decision.Reason {
	case ReasonNotStarted:
		base = ErrLicenseNotStarted
	case ReasonSampleNotStarted:
		base = ErrSampleNotStarted
	case ReasonSampleExpired:
		base = ErrSampleExpired
	case ReasonGraceDeniedClockAnomaly:
		base = errors.Join(ErrLicenseExpired, ErrClockAnomaly)
	case ReasonExpired:
		base = ErrLicenseExpired
	default:
		base = ErrLicenseExpired
	}
	if decision.ClockAnomaly() && decision.Reason != ReasonGraceDeniedClockAnomaly {
		base = errors.Join(base, ErrClockAnomaly)
	}
	return fmt.Errorf("%w: sample %s (%s)", base, decision.SampleID, decision.Reason)
}
