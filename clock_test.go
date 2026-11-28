package clearkey

import (
	"testing"
	"time"
)

type stepSampler struct {
	wall    time.Time
	elapsed time.Duration
}

func (s *stepSampler) Sample() MonotonicSample {
	return MonotonicSample{Wall: s.wall, Elapsed: s.elapsed}
}

func TestMonotonicClockKeepsEffectiveTimeOnWallRollback(t *testing.T) {
	base := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	sampler := &stepSampler{wall: base}
	clock, err := NewMonotonicClock(sampler)
	if err != nil {
		t.Fatal(err)
	}
	first := clock.Now()
	if !first.Effective.Equal(base) || first.State != ClockOK {
		t.Fatalf("unexpected initial reading: %+v", first)
	}

	sampler.elapsed = 30 * time.Minute
	beforeRollback := clock.Now()
	sampler.wall = base.Add(-6 * time.Hour)
	sampler.elapsed = 31 * time.Minute
	afterRollback := clock.Now()

	if !afterRollback.Effective.Equal(beforeRollback.Effective.Add(time.Minute)) {
		t.Fatalf("effective time regressed: before=%s after=%s",
			beforeRollback.Effective, afterRollback.Effective)
	}
	if afterRollback.State != ClockWallRollback || !afterRollback.Anomalous() {
		t.Fatalf("rollback was not classified: %+v", afterRollback)
	}
	if afterRollback.Drift <= 0 {
		t.Fatalf("expected positive drift while wall clock is behind: %s", afterRollback.Drift)
	}
}

func TestCheckpointPreventsExpiredLicenseRevivalAfterRestart(t *testing.T) {
	base := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	license := License{
		ID:        "license-a",
		SessionID: "session-a",
		StartsAt:  base,
		ExpiresAt: base.Add(10 * time.Minute),
	}
	beforeRestart := &stepSampler{wall: base}
	clock, err := NewMonotonicClock(beforeRestart)
	if err != nil {
		t.Fatal(err)
	}
	beforeRestart.wall = base.Add(11 * time.Minute)
	beforeRestart.elapsed = 11 * time.Minute
	expired, err := EvaluateLicense(license, clock.Now(), ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if expired.Allowed {
		t.Fatal("license unexpectedly valid before checkpoint")
	}
	checkpoint := clock.Checkpoint()

	// Simulate a restart with the wall clock set back to before the license.
	afterRestart := &stepSampler{wall: base}
	restored, err := NewMonotonicClock(afterRestart)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.Restore(checkpoint); err != nil {
		t.Fatal(err)
	}
	reading := restored.Now()
	if reading.State != ClockWallRollback {
		t.Fatalf("expected rollback after restore, got %s", reading.State)
	}
	decision, err := EvaluateLicense(license, reading, ValidationPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Reason != ReasonExpired || !decision.ClockAnomaly() {
		t.Fatalf("expired license revived after restart: %+v", decision)
	}
}

func TestCheckpointRoundTripVersion(t *testing.T) {
	base := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	clock, err := NewMonotonicClock(&stepSampler{wall: base})
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := clock.Checkpoint()
	if checkpoint.Version != ClockCheckpointVersion {
		t.Fatalf("version=%d", checkpoint.Version)
	}
	if !checkpoint.Trusted.Equal(base) {
		t.Fatalf("trusted=%s", checkpoint.Trusted)
	}
}

type memoryCheckpointStore struct {
	checkpoint ClockCheckpoint
}

func (s *memoryCheckpointStore) LoadClock() (ClockCheckpoint, error) {
	return s.checkpoint, nil
}

func (s *memoryCheckpointStore) SaveClock(checkpoint ClockCheckpoint) error {
	s.checkpoint = checkpoint
	return nil
}

func TestOpenMonotonicClockLoadsCheckpoint(t *testing.T) {
	base := time.Date(2026, 11, 29, 13, 0, 0, 0, time.UTC)
	store := &memoryCheckpointStore{checkpoint: ClockCheckpoint{
		Version: ClockCheckpointVersion,
		Trusted: base.Add(time.Hour),
		Wall:    base.Add(time.Hour),
		SavedAt: base.Add(time.Hour),
	}}
	clock, loaded, err := OpenMonotonicClock(&stepSampler{wall: base}, store, ClockOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !loaded {
		t.Fatal("checkpoint was not loaded")
	}
	reading := clock.Now()
	if !reading.Effective.Equal(base.Add(time.Hour)) || !reading.Anomalous() {
		t.Fatalf("checkpoint floor not enforced: %+v", reading)
	}

	if err := clock.SaveCheckpoint(store); err != nil {
		t.Fatal(err)
	}
	if !store.checkpoint.Trusted.Equal(base.Add(time.Hour)) {
		t.Fatalf("saved trusted=%s", store.checkpoint.Trusted)
	}
}

func TestRestoreNeverLowersTrustedFloor(t *testing.T) {
	base := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	clock, err := NewMonotonicClock(&stepSampler{wall: base})
	if err != nil {
		t.Fatal(err)
	}
	older := ClockCheckpoint{
		Version: ClockCheckpointVersion,
		Trusted: base.Add(-time.Hour),
		Wall:    base.Add(-time.Hour),
		SavedAt: base.Add(-time.Hour),
	}
	if err := clock.Restore(older); err != nil {
		t.Fatal(err)
	}
	reading := clock.Now()
	if reading.Effective.Before(base) {
		t.Fatalf("trusted floor moved backwards: %s", reading.Effective)
	}
}
