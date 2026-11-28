package clearkey

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidLicense    = errors.New("clearkey: invalid license")
	ErrLicenseNotFound   = errors.New("clearkey: license not found")
	ErrLicenseNotStarted = errors.New("clearkey: license not started")
	ErrLicenseExpired    = errors.New("clearkey: license expired")
	ErrClockAnomaly      = errors.New("clearkey: clock anomaly")
	ErrKeyNotFound       = errors.New("clearkey: key not found")
)

// ClearKey is one octet key from a ClearKey license.
type ClearKey struct {
	KID string
	Key []byte
}

// License is the offline validity window and key material for one ClearKey
// session. StartsAt and ExpiresAt are inclusive boundaries.
type License struct {
	ID          string
	SessionID   string
	ContentID   string
	StartsAt    time.Time
	ExpiresAt   time.Time
	IssuedAt    time.Time
	Generation  uint64
	GracePeriod time.Duration
	Keys        []ClearKey
}

// Validate checks the structural invariants required for safe evaluation.
func (l License) Validate() error {
	if l.ID == "" {
		return fmt.Errorf("%w: missing id", ErrInvalidLicense)
	}
	if l.StartsAt.IsZero() || l.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: missing validity boundary", ErrInvalidLicense)
	}
	if !l.ExpiresAt.After(l.StartsAt) {
		return fmt.Errorf("%w: expiry must be after start", ErrInvalidLicense)
	}
	if l.GracePeriod < 0 {
		return fmt.Errorf("%w: negative grace period", ErrInvalidLicense)
	}
	seen := make(map[string]struct{}, len(l.Keys))
	for _, key := range l.Keys {
		if key.KID == "" || len(key.Key) == 0 {
			return fmt.Errorf("%w: incomplete key", ErrInvalidLicense)
		}
		if _, exists := seen[key.KID]; exists {
			return fmt.Errorf("%w: duplicate key id %q", ErrInvalidLicense, key.KID)
		}
		seen[key.KID] = struct{}{}
	}
	return nil
}

// Key looks up a ClearKey value by key id. The returned bytes are a copy.
func (l License) Key(kid string) ([]byte, bool) {
	for _, key := range l.Keys {
		if key.KID == kid {
			out := make([]byte, len(key.Key))
			copy(out, key.Key)
			return out, true
		}
	}
	return nil, false
}

// GracePolicy controls the only allowed extension beyond ExpiresAt.
//
// MaxGrace is required to enable grace. The effective grace is the smaller of
// MaxGrace and License.GracePeriod. A zero policy disables grace completely.
type GracePolicy struct {
	MaxGrace              time.Duration
	AllowWithClockAnomaly bool
}

// ValidationPolicy contains the non-license parameters for a decision.
type ValidationPolicy struct {
	Grace          GracePolicy
	StartTolerance time.Duration
}

func (p ValidationPolicy) validate() error {
	if p.Grace.MaxGrace < 0 || p.StartTolerance < 0 {
		return fmt.Errorf("%w: negative policy duration", ErrInvalidLicense)
	}
	return nil
}

// LicenseReason explains a license decision. It is stable for logs and tests.
type LicenseReason string

const (
	ReasonValid                   LicenseReason = "valid"
	ReasonNotStarted              LicenseReason = "not_started"
	ReasonExpired                 LicenseReason = "expired"
	ReasonGrace                   LicenseReason = "grace"
	ReasonGraceDeniedClockAnomaly LicenseReason = "grace_denied_clock_anomaly"
)

// LicenseDecision is the result of checking one license against one trusted
// clock reading. ClockAnomaly is diagnostic and does not by itself invalidate
// the normal validity window.
type LicenseDecision struct {
	LicenseID  string
	Allowed    bool
	InGrace    bool
	Reason     LicenseReason
	GraceUsed  time.Duration
	ClockState ClockState
	Evidence   ClockReading
}

// ClockAnomaly reports whether the decision was made while the device clock
// was demonstrably inconsistent with the trusted timeline.
func (d LicenseDecision) ClockAnomaly() bool {
	return d.ClockState.ClockAnomaly()
}

// EvaluateLicense checks a license using the supplied trusted reading. Checks
// never use Reading.Wall.
func EvaluateLicense(license License, reading ClockReading, policy ValidationPolicy) (LicenseDecision, error) {
	if err := license.Validate(); err != nil {
		return LicenseDecision{}, err
	}
	if err := policy.validate(); err != nil {
		return LicenseDecision{}, err
	}
	if reading.Effective.IsZero() {
		return LicenseDecision{}, fmt.Errorf("%w: zero effective time", ErrInvalidClock)
	}

	decision := LicenseDecision{
		LicenseID:  license.ID,
		ClockState: reading.State,
		Evidence:   reading,
	}
	if reading.Effective.Before(license.StartsAt.Add(-policy.StartTolerance)) {
		decision.Reason = ReasonNotStarted
		return decision, nil
	}
	if !reading.Effective.After(license.ExpiresAt) {
		decision.Allowed = true
		decision.Reason = ReasonValid
		return decision, nil
	}

	grace := license.GracePeriod
	if grace > policy.Grace.MaxGrace {
		grace = policy.Grace.MaxGrace
	}
	if grace <= 0 {
		decision.Reason = ReasonExpired
		return decision, nil
	}
	if reading.Effective.After(license.ExpiresAt.Add(grace)) {
		decision.Reason = ReasonExpired
		return decision, nil
	}
	if reading.Anomalous() && !policy.Grace.AllowWithClockAnomaly {
		decision.Reason = ReasonGraceDeniedClockAnomaly
		return decision, nil
	}

	decision.Allowed = true
	decision.InGrace = true
	decision.Reason = ReasonGrace
	decision.GraceUsed = reading.Effective.Sub(license.ExpiresAt)
	return decision, nil
}

// LicenseValidator binds a trusted clock and a policy.
type LicenseValidator struct {
	clock  Clock
	policy ValidationPolicy
}

// NewLicenseValidator creates a validator. A nil clock or negative policy
// duration is rejected.
func NewLicenseValidator(clock Clock, policy ValidationPolicy) (*LicenseValidator, error) {
	if clock == nil {
		return nil, fmt.Errorf("%w: nil clock", ErrInvalidClock)
	}
	if err := policy.validate(); err != nil {
		return nil, err
	}
	return &LicenseValidator{clock: clock, policy: policy}, nil
}

// Evaluate samples the trusted clock and checks the license.
func (v *LicenseValidator) Evaluate(license License) (LicenseDecision, error) {
	if v == nil || v.clock == nil {
		return LicenseDecision{}, fmt.Errorf("%w: nil validator clock", ErrInvalidClock)
	}
	return EvaluateLicense(license, v.clock.Now(), v.policy)
}
