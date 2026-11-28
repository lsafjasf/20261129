package clearkey

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrSessionNotFound = errors.New("clearkey: session not found")
	ErrSessionExists   = errors.New("clearkey: session already exists")
	ErrInvalidRenewal  = errors.New("clearkey: invalid renewal")
)

// Session is one offline ClearKey session and its currently installed license.
type Session struct {
	ID      string
	License License
	Renewed bool
}

// SessionDecision combines the current license decision with session identity.
// A clock anomaly is reported separately from an expired license so callers can
// distinguish suspicious device time from a valid, server-issued renewal.
type SessionDecision struct {
	LicenseDecision
	SessionID  string
	Generation uint64
	Renewed    bool
}

// ValidateRenewal checks that next is a real extension of current. The local
// wall clock is intentionally not consulted: a rollback, a changed device time,
// or merely asking again cannot turn an expired license into a renewal.
func ValidateRenewal(current, next License) error {
	if err := current.Validate(); err != nil {
		return fmt.Errorf("%w: current license: %v", ErrInvalidRenewal, err)
	}
	if err := next.Validate(); err != nil {
		return fmt.Errorf("%w: next license: %v", ErrInvalidRenewal, err)
	}
	if current.SessionID == "" || next.SessionID != current.SessionID {
		return fmt.Errorf("%w: session id mismatch", ErrInvalidRenewal)
	}
	if current.ContentID != "" && next.ContentID != current.ContentID {
		return fmt.Errorf("%w: content id mismatch", ErrInvalidRenewal)
	}
	if next.Generation <= current.Generation {
		return fmt.Errorf("%w: generation %d is not newer than %d",
			ErrInvalidRenewal, next.Generation, current.Generation)
	}
	if !next.ExpiresAt.After(current.ExpiresAt) {
		return fmt.Errorf("%w: renewal does not extend expiry", ErrInvalidRenewal)
	}
	if !current.IssuedAt.IsZero() {
		if next.IssuedAt.IsZero() || next.IssuedAt.Before(current.IssuedAt) {
			return fmt.Errorf("%w: missing or older issue time", ErrInvalidRenewal)
		}
	}
	if next.ID == current.ID {
		return fmt.Errorf("%w: license id must change", ErrInvalidRenewal)
	}
	return nil
}

type sessionState struct {
	license License
	renewed bool
}

// SessionManager owns the current license for each offline session. It never
// treats clock movement as an implicit renewal.
type SessionManager struct {
	mu       sync.RWMutex
	clock    Clock
	policy   ValidationPolicy
	sessions map[string]sessionState
	licenses map[string]string
}

// NewSessionManager creates a manager backed by a trusted clock.
func NewSessionManager(clock Clock, policy ValidationPolicy) (*SessionManager, error) {
	if clock == nil {
		return nil, fmt.Errorf("%w: nil session clock", ErrInvalidClock)
	}
	if err := policy.validate(); err != nil {
		return nil, err
	}
	return &SessionManager{
		clock:    clock,
		policy:   policy,
		sessions: make(map[string]sessionState),
		licenses: make(map[string]string),
	}, nil
}

// Activate installs the first license for a session.
func (m *SessionManager) Activate(license License) error {
	if m == nil {
		return fmt.Errorf("%w: nil session manager", ErrSessionNotFound)
	}
	if err := license.Validate(); err != nil {
		return err
	}
	if license.SessionID == "" {
		return fmt.Errorf("%w: missing session id", ErrInvalidLicense)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[license.SessionID]; exists {
		return fmt.Errorf("%w: %s", ErrSessionExists, license.SessionID)
	}
	if _, exists := m.licenses[license.ID]; exists {
		return fmt.Errorf("%w: duplicate license id %s", ErrInvalidLicense, license.ID)
	}
	m.sessions[license.SessionID] = sessionState{license: cloneLicense(license)}
	m.licenses[license.ID] = license.SessionID
	return nil
}

// Renew installs next as the current license for currentLicenseID's session.
// The old license is retained in the manager's identity map so stale cached
// samples can never be rebound to the renewed license.
func (m *SessionManager) Renew(currentLicenseID string, next License) error {
	if m == nil {
		return fmt.Errorf("%w: nil session manager", ErrSessionNotFound)
	}
	if err := next.Validate(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	sessionID, exists := m.licenses[currentLicenseID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, currentLicenseID)
	}
	state, exists := m.sessions[sessionID]
	if !exists || state.license.ID != currentLicenseID {
		return fmt.Errorf("%w: license %s is not current", ErrInvalidRenewal, currentLicenseID)
	}
	if err := ValidateRenewal(state.license, next); err != nil {
		return err
	}
	if _, duplicate := m.licenses[next.ID]; duplicate {
		return fmt.Errorf("%w: duplicate license id %s", ErrInvalidLicense, next.ID)
	}

	state.license = cloneLicense(next)
	state.renewed = true
	m.sessions[sessionID] = state
	m.licenses[next.ID] = sessionID
	return nil
}

// Check evaluates the session's current license against the trusted clock.
func (m *SessionManager) Check(sessionID string) (SessionDecision, error) {
	if m == nil {
		return SessionDecision{}, fmt.Errorf("%w: nil session manager", ErrSessionNotFound)
	}
	state, err := m.snapshot(sessionID)
	if err != nil {
		return SessionDecision{}, err
	}

	decision, err := EvaluateLicense(state.license, m.clock.Now(), m.policy)
	if err != nil {
		return SessionDecision{}, err
	}
	return SessionDecision{
		LicenseDecision: decision,
		SessionID:       sessionID,
		Generation:      state.license.Generation,
		Renewed:         state.renewed,
	}, nil
}

// Key returns ClearKey key material only while the session's own license is
// currently usable. The returned bytes are a copy.
func (m *SessionManager) Key(sessionID, kid string) ([]byte, SessionDecision, error) {
	if m == nil {
		return nil, SessionDecision{}, fmt.Errorf("%w: nil session manager", ErrSessionNotFound)
	}
	state, err := m.snapshot(sessionID)
	if err != nil {
		return nil, SessionDecision{}, err
	}
	licenseDecision, err := EvaluateLicense(state.license, m.clock.Now(), m.policy)
	if err != nil {
		return nil, SessionDecision{}, err
	}
	decision := SessionDecision{
		LicenseDecision: licenseDecision,
		SessionID:       sessionID,
		Generation:      state.license.Generation,
		Renewed:         state.renewed,
	}
	if !decision.Allowed {
		return nil, decision, licenseDecisionError(decision.LicenseDecision, "session "+sessionID)
	}
	key, ok := state.license.Key(kid)
	if !ok {
		return nil, decision, fmt.Errorf("%w: session %s key %s", ErrKeyNotFound, sessionID, kid)
	}
	return key, decision, nil
}

// Current returns a defensive copy of the session.
func (m *SessionManager) Current(sessionID string) (Session, error) {
	if m == nil {
		return Session{}, fmt.Errorf("%w: nil session manager", ErrSessionNotFound)
	}
	state, err := m.snapshot(sessionID)
	if err != nil {
		return Session{}, err
	}
	return Session{
		ID:      sessionID,
		License: state.license,
		Renewed: state.renewed,
	}, nil
}

func (m *SessionManager) snapshot(sessionID string) (sessionState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	state, exists := m.sessions[sessionID]
	if !exists {
		return sessionState{}, fmt.Errorf("%w: %s", ErrSessionNotFound, sessionID)
	}
	state.license = cloneLicense(state.license)
	return state, nil
}

func licenseDecisionError(decision LicenseDecision, subject string) error {
	var base error
	switch decision.Reason {
	case ReasonNotStarted:
		base = ErrLicenseNotStarted
	case ReasonGraceDeniedClockAnomaly:
		base = errors.Join(ErrLicenseExpired, ErrClockAnomaly)
	default:
		base = ErrLicenseExpired
	}
	if decision.ClockAnomaly() && decision.Reason != ReasonGraceDeniedClockAnomaly {
		base = errors.Join(base, ErrClockAnomaly)
	}
	return fmt.Errorf("%w: %s (%s)", base, subject, decision.Reason)
}

func cloneLicense(license License) License {
	out := license
	out.Keys = make([]ClearKey, len(license.Keys))
	for i, key := range license.Keys {
		out.Keys[i] = ClearKey{KID: key.KID, Key: append([]byte(nil), key.Key...)}
	}
	return out
}
