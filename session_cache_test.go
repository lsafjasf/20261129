package clearkey

import (
	"errors"
	"testing"
	"time"
)

func renewalLicense(current License, generation uint64) License {
	next := current
	next.ID = "license-renewed"
	next.Generation = generation
	next.IssuedAt = current.ExpiresAt.Add(time.Minute)
	next.StartsAt = current.StartsAt
	next.ExpiresAt = current.ExpiresAt.Add(2 * time.Hour)
	return next
}

func TestSessionRenewalRequiresNewGeneration(t *testing.T) {
	license := testLicense()
	clock := NewManualClock(license.StartsAt.Add(5 * time.Minute))
	manager, err := NewSessionManager(clock, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Activate(license); err != nil {
		t.Fatal(err)
	}
	decision, err := manager.Check(license.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || decision.Renewed {
		t.Fatalf("unexpected initial session decision: %+v", decision)
	}
	key, _, err := manager.Key(license.SessionID, "kid-a")
	if err != nil {
		t.Fatal(err)
	}
	if string(key) != "0123456789abcdef" {
		t.Fatalf("unexpected key %q", key)
	}
	key[0] = 'X'
	if copied, _, err := manager.Key(license.SessionID, "kid-a"); err != nil || copied[0] != '0' {
		t.Fatalf("key was not defensively copied: key=%q err=%v", copied, err)
	}

	// Asking again with the old license is not a renewal, no matter what the
	// device clock says.
	if err := manager.Renew(license.ID, license); !errors.Is(err, ErrInvalidRenewal) {
		t.Fatalf("expected invalid renewal, got %v", err)
	}

	next := renewalLicense(license, 1)
	if err := manager.Renew(license.ID, next); err != nil {
		t.Fatal(err)
	}
	decision, err = manager.Check(license.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || !decision.Renewed || decision.Generation != 1 {
		t.Fatalf("genuine renewal not applied: %+v", decision)
	}

	// A stale lease cannot be used to install another license.
	if err := manager.Renew(license.ID, renewalLicense(next, 2)); !errors.Is(err, ErrInvalidRenewal) {
		t.Fatalf("expected stale renewal rejection, got %v", err)
	}
}

func TestExpiredSessionIsNotRenewedByClockRollback(t *testing.T) {
	license := testLicense()
	clock := NewManualClock(license.StartsAt)
	manager, err := NewSessionManager(clock, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Activate(license); err != nil {
		t.Fatal(err)
	}

	expired := license.ExpiresAt.Add(time.Minute)
	clock.Set(ClockReading{
		Wall:      license.StartsAt,
		Effective: expired,
		State:     ClockWallRollback,
	})
	decision, err := manager.Check(license.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != ReasonExpired || !decision.ClockAnomaly() {
		t.Fatalf("rollback revived expired session: %+v", decision)
	}
	if _, _, err := manager.Key(license.SessionID, "kid-a"); !errors.Is(err, ErrLicenseExpired) ||
		!errors.Is(err, ErrClockAnomaly) {
		t.Fatalf("expired rollback returned key: %v", err)
	}

	next := renewalLicense(license, 1)
	if err := manager.Renew(license.ID, next); err != nil {
		t.Fatalf("explicit renewal should be accepted: %v", err)
	}
	decision, err = manager.Check(license.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || !decision.ClockAnomaly() || decision.Reason != ReasonValid {
		t.Fatalf("renewal was not distinguished from clock anomaly: %+v", decision)
	}
}

func TestCachedSamplesUseTheirOwnLicenseWindow(t *testing.T) {
	base := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	licenseA := License{
		ID: "license-a", SessionID: "session-a",
		StartsAt: base, ExpiresAt: base.Add(10 * time.Minute),
	}
	licenseB := License{
		ID: "license-b", SessionID: "session-b",
		StartsAt: base.Add(20 * time.Minute), ExpiresAt: base.Add(30 * time.Minute),
	}
	clock := NewManualClock(base.Add(5 * time.Minute))
	cache, err := NewSampleCache(clock, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(licenseA, CachedSample{ID: "sample-a", Data: []byte("a")}); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(licenseB, CachedSample{ID: "sample-b", Data: []byte("b")}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Get("sample-a"); err != nil {
		t.Fatalf("sample A should be valid: %v", err)
	}
	if _, err := cache.Get("sample-b"); !errors.Is(err, ErrLicenseNotStarted) {
		t.Fatalf("sample B should not have started: %v", err)
	}

	clock.Set(readingAt(base.Add(25*time.Minute), ClockOK))
	if _, err := cache.Get("sample-a"); !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("sample A should be expired: %v", err)
	}
	if _, err := cache.Get("sample-b"); err != nil {
		t.Fatalf("sample B should be valid: %v", err)
	}
}

func TestSampleSpecificExpiryIsStricterThanLicense(t *testing.T) {
	license := testLicense()
	clock := NewManualClock(license.StartsAt.Add(11 * time.Minute))
	cache, err := NewSampleCache(clock, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	sample := CachedSample{
		ID:         "early-expiry",
		ValidUntil: license.StartsAt.Add(10 * time.Minute),
	}
	if err := cache.Put(license, sample); err != nil {
		t.Fatal(err)
	}
	_, decision, err := cache.Inspect(sample.ID)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != ReasonSampleExpired {
		t.Fatalf("sample-specific expiry ignored: %+v", decision)
	}
	if _, err := cache.Get(sample.ID); !errors.Is(err, ErrSampleExpired) {
		t.Fatalf("expected sample expired error, got %v", err)
	}
}

func TestRenewalDoesNotReviveOldCachedSample(t *testing.T) {
	old := testLicense()
	clock := NewManualClock(old.ExpiresAt.Add(time.Minute))
	manager, err := NewSessionManager(clock, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewSampleCache(clock, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Activate(old); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(old, CachedSample{ID: "old-sample"}); err != nil {
		t.Fatal(err)
	}

	next := renewalLicense(old, 1)
	if err := manager.Renew(old.ID, next); err != nil {
		t.Fatal(err)
	}
	decision, err := manager.Check(old.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("renewed session should be valid: %+v", decision)
	}
	if _, err := cache.Get("old-sample"); !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("old sample must stay expired after renewal: %v", err)
	}

	if err := cache.Put(next, CachedSample{ID: "new-sample"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Get("new-sample"); err != nil {
		t.Fatalf("new sample should be valid: %v", err)
	}
}

func TestCacheAppliesBoundedGracePerSample(t *testing.T) {
	license := testLicense()
	policy := ValidationPolicy{Grace: GracePolicy{MaxGrace: 2 * time.Minute}}
	clock := NewManualClock(license.ExpiresAt.Add(time.Minute))
	cache, err := NewSampleCache(clock, policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(license, CachedSample{ID: "grace-sample"}); err != nil {
		t.Fatal(err)
	}
	if _, decision, err := cache.Inspect("grace-sample"); err != nil {
		t.Fatal(err)
	} else if !decision.Allowed || !decision.InGrace {
		t.Fatalf("sample should be in grace: %+v", decision)
	}

	clock.Set(ClockReading{
		Wall:      license.StartsAt,
		Effective: license.ExpiresAt.Add(time.Minute),
		State:     ClockWallRollback,
	})
	_, decision, err := cache.Inspect("grace-sample")
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != ReasonGraceDeniedClockAnomaly {
		t.Fatalf("clock anomaly bypassed grace policy: %+v", decision)
	}
	if _, err := cache.Get("grace-sample"); !errors.Is(err, ErrClockAnomaly) {
		t.Fatalf("expected clock anomaly error, got %v", err)
	}
}

func TestCacheRejectsSampleOutsideLicense(t *testing.T) {
	license := testLicense()
	cache, err := NewSampleCache(NewManualClock(license.StartsAt), ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	err = cache.Put(license, CachedSample{
		ID:         "too-late",
		ValidUntil: license.ExpiresAt.Add(time.Second),
	})
	if !errors.Is(err, ErrSampleMismatch) {
		t.Fatalf("expected mismatch, got %v", err)
	}
}
