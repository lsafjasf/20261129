package clearkey

import (
	"testing"
	"time"
)

func testLicense() License {
	base := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	return License{
		ID:          "license-a",
		SessionID:   "session-a",
		ContentID:   "content-a",
		StartsAt:    base,
		ExpiresAt:   base.Add(time.Hour),
		IssuedAt:    base.Add(-time.Minute),
		GracePeriod: 5 * time.Minute,
		Keys:        []ClearKey{{KID: "kid-a", Key: []byte("0123456789abcdef")}},
	}
}

func readingAt(effective time.Time, state ClockState) ClockReading {
	return ClockReading{
		Wall:      effective,
		Effective: effective,
		State:     state,
	}
}

func TestEvaluateLicenseBoundaries(t *testing.T) {
	license := testLicense()
	policy := ValidationPolicy{StartTolerance: time.Minute}
	tests := []struct {
		name    string
		now     time.Time
		allowed bool
		reason  LicenseReason
	}{
		{"tolerance start", license.StartsAt.Add(-time.Minute), true, ReasonValid},
		{"before start", license.StartsAt.Add(-time.Minute - time.Nanosecond), false, ReasonNotStarted},
		{"at start", license.StartsAt, true, ReasonValid},
		{"at expiry", license.ExpiresAt, true, ReasonValid},
		{"after expiry no grace", license.ExpiresAt.Add(time.Nanosecond), false, ReasonExpired},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision, err := EvaluateLicense(license, readingAt(test.now, ClockOK), policy)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Allowed != test.allowed || decision.Reason != test.reason {
				t.Fatalf("got allowed=%v reason=%s, want allowed=%v reason=%s",
					decision.Allowed, decision.Reason, test.allowed, test.reason)
			}
		})
	}
}

func TestGraceIsCappedAndAnomalyRequiresExplicitOptIn(t *testing.T) {
	license := testLicense()
	policy := ValidationPolicy{
		Grace: GracePolicy{MaxGrace: 2 * time.Minute},
	}
	atGrace := license.ExpiresAt.Add(time.Minute)
	decision, err := EvaluateLicense(license, readingAt(atGrace, ClockOK), policy)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || !decision.InGrace || decision.Reason != ReasonGrace {
		t.Fatalf("expected bounded grace: %+v", decision)
	}
	if decision.GraceUsed != time.Minute {
		t.Fatalf("grace used=%s", decision.GraceUsed)
	}

	atCap := license.ExpiresAt.Add(2 * time.Minute)
	decision, err = EvaluateLicense(license, readingAt(atCap, ClockOK), policy)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || !decision.InGrace {
		t.Fatalf("grace cap should be inclusive: %+v", decision)
	}

	pastCap := atCap.Add(time.Nanosecond)
	decision, err = EvaluateLicense(license, readingAt(pastCap, ClockOK), policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != ReasonExpired {
		t.Fatalf("grace exceeded: %+v", decision)
	}

	decision, err = EvaluateLicense(license,
		readingAt(atGrace, ClockWallRollback), policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != ReasonGraceDeniedClockAnomaly ||
		!decision.ClockAnomaly() {
		t.Fatalf("grace must be denied during clock anomaly: %+v", decision)
	}

	policy.Grace.AllowWithClockAnomaly = true
	decision, err = EvaluateLicense(license,
		readingAt(atGrace, ClockWallRollback), policy)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || !decision.InGrace || !decision.ClockAnomaly() {
		t.Fatalf("explicit anomaly grace policy was not honored: %+v", decision)
	}
}

func TestLicenseRejectsInvalidWindowAndKey(t *testing.T) {
	license := testLicense()
	license.ExpiresAt = license.StartsAt
	if err := license.Validate(); err == nil {
		t.Fatal("expected invalid license window")
	}

	license = testLicense()
	license.Keys[0].Key = nil
	if err := license.Validate(); err == nil {
		t.Fatal("expected invalid empty key")
	}
}
