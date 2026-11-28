package drm

import (
	"errors"
	"testing"
	"time"
)

func TestPauseResumeRejectsExpiredLicense(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base

	// License valid for one hour.
	armEpochAt(t, s, 1, kid(1), now, now.Add(time.Hour))
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: kid(1)}, now); err != nil {
		t.Fatal(err)
	}

	if err := s.Pause(now.Add(10 * time.Minute)); err != nil {
		t.Fatal(err)
	}

	// Resume inside the window: fine.
	if err := s.Resume(now.Add(20 * time.Minute)); err != nil {
		t.Fatalf("resume within window: %v", err)
	}

	if err := s.Pause(now.Add(30 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Two hours later, the license lapsed while paused.
	err := s.Resume(now.Add(2 * time.Hour))
	if !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("resume err = %v, want ErrLicenseExpired", err)
	}
	if got := s.State(); got != StatePaused {
		t.Fatalf("state after failed resume = %s, want Paused", got)
	}

	// Installing a renewed license for the same epoch/key re-arms it.
	renewed := licenseFor(1, kid(1), now.Add(90*time.Minute), 3*time.Hour)
	if err := s.InstallLicense(renewed); err != nil {
		t.Fatalf("renewal: %v", err)
	}
	if phase := s.PhaseAt(1, now.Add(2*time.Hour)); phase != PhaseArmed {
		t.Fatalf("phase after renewal = %s, want Armed", phase)
	}
	if err := s.Resume(now.Add(2 * time.Hour)); err != nil {
		t.Fatalf("resume after renewal: %v", err)
	}
	if got := s.State(); got != StatePlaying {
		t.Fatalf("state = %s, want Playing", got)
	}
}

func TestSampleRejectedWhilePausedAndAfterStop(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	armEpoch(t, s, 1, kid(1), now)

	if err := s.Pause(now); err != nil {
		t.Fatal(err)
	}
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: kid(1)}, now)
	if !errors.Is(err, ErrSessionNotPlaying) {
		t.Fatalf("paused sample err = %v, want ErrSessionNotPlaying", err)
	}

	if err := s.Resume(now); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	if err := s.SubmitSample(Sample{Sequence: 1, Epoch: 1, KeyID: kid(1)}, now); !errors.Is(err, ErrStopped) {
		t.Fatalf("stopped sample err = %v, want ErrStopped", err)
	}
	if err := s.ObservePSSH(2, psshWith(kid(2))); !errors.Is(err, ErrStopped) {
		t.Fatalf("stopped pssh err = %v, want ErrStopped", err)
	}
}

func TestExpiredLicenseBlocksGateAndRenewalReopens(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	armEpochAt(t, s, 1, kid(1), now, now.Add(time.Hour))

	later := now.Add(2 * time.Hour)
	if phase := s.PhaseAt(1, later); phase != PhaseExpired {
		t.Fatalf("phase = %s, want Expired", phase)
	}
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: kid(1)}, later)
	if !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("gate err = %v, want ErrLicenseExpired", err)
	}

	if err := s.InstallLicense(licenseFor(1, kid(1), later.Add(-time.Minute), time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: kid(1)}, later); err != nil {
		t.Fatalf("renewed gate: %v", err)
	}
}

func TestOldEpochSamplesRemainUsableWithValidLicense(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	armEpoch(t, s, 1, kid(1), now)
	armEpoch(t, s, 2, kid(2), now)

	// Newest sample sets the active epoch to 2...
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 2, KeyID: kid(2)}, now); err != nil {
		t.Fatal(err)
	}
	// ...but a delayed buffered fragment from epoch 1 still decrypts with its
	// own key. It is stale-key rejection only when the key itself is wrong.
	if err := s.SubmitSample(Sample{Sequence: 9, Epoch: 1, KeyID: kid(1)}, now); err != nil {
		t.Fatalf("old epoch buffered sample: %v", err)
	}
}

func armEpochAt(t *testing.T, s *Session, epoch EpochID, k KeyID, now, notAfter time.Time) {
	t.Helper()
	if err := s.AnnounceRotation(epoch); err != nil {
		t.Fatalf("announce: %v", err)
	}
	if err := s.ObservePSSH(epoch, psshWith(k)); err != nil {
		t.Fatalf("pssh: %v", err)
	}
	if err := s.ObserveSampleGroup(SampleGroup{Epoch: epoch, KeyID: k}); err != nil {
		t.Fatalf("group: %v", err)
	}
	if err := s.InstallLicense(licenseFor(epoch, k, now.Add(-time.Minute), notAfter.Sub(now.Add(-time.Minute)))); err != nil {
		t.Fatalf("license: %v", err)
	}
}
