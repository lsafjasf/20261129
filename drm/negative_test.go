package drm

import (
	"errors"
	"testing"
	"time"
)

func TestLifecycleTransitionGuards(t *testing.T) {
	s := NewSession()
	// Start is required before Pause/Resume.
	if err := s.Pause(base); !errors.Is(err, ErrSessionNotPlaying) {
		t.Fatalf("Pause from Idle err = %v", err)
	}
	if err := s.Resume(base); !errors.Is(err, ErrSessionNotPlaying) {
		t.Fatalf("Resume from Idle err = %v", err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); !errors.Is(err, ErrSessionNotPlaying) {
		t.Fatalf("double Start err = %v", err)
	}
	if err := s.Resume(base); !errors.Is(err, ErrSessionNotPlaying) {
		t.Fatalf("Resume while Playing err = %v", err)
	}
	if err := s.Pause(base); err != nil {
		t.Fatal(err)
	}
	if err := s.Pause(base); !errors.Is(err, ErrSessionNotPlaying) {
		t.Fatalf("double Pause err = %v", err)
	}
	if err := s.Resume(base); err != nil {
		t.Fatal(err)
	}

	// Everything is rejected after Stop.
	s.Stop()
	if err := s.Start(); !errors.Is(err, ErrStopped) {
		t.Fatalf("Start after Stop err = %v", err)
	}
	if err := s.AnnounceRotation(3); !errors.Is(err, ErrStopped) {
		t.Fatalf("Announce after Stop err = %v", err)
	}
	if err := s.ObserveSampleGroup(SampleGroup{Epoch: 3}); !errors.Is(err, ErrStopped) {
		t.Fatalf("Group after Stop err = %v", err)
	}
	if err := s.Pause(base); !errors.Is(err, ErrStopped) {
		t.Fatalf("Pause after Stop err = %v", err)
	}
	if err := s.Resume(base); !errors.Is(err, ErrStopped) {
		t.Fatalf("Resume after Stop err = %v", err)
	}
	if err := s.InstallLicense(licenseFor(3, kid(3), base, 0)); !errors.Is(err, ErrStopped) {
		t.Fatalf("Install after Stop err = %v", err)
	}
}

func TestRejectEmptyLicenseWindowAndEpochZero(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	err := s.InstallLicense(licenseFor(1, kid(1), base, 0))
	if !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("empty window err = %v, want ErrLicenseExpired", err)
	}
	if err := s.ObservePSSH(0, psshWith(kid(0))); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("epoch zero pssh err = %v, want ErrOutOfOrder", err)
	}
}

func TestFutureDatedLicenseNotYetValid(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	armEpochAt(t, s, 1, kid(1), base.Add(time.Hour), base.Add(2*time.Hour))
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: kid(1)}, base)
	if !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("not-yet-valid license err = %v, want ErrLicenseExpired", err)
	}
}

func TestResumeWithoutActiveEpochIsAllowed(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if err := s.Pause(base); err != nil {
		t.Fatal(err)
	}
	// No sample ever submitted: nothing to validate, resume succeeds.
	if err := s.Resume(base); err != nil {
		t.Fatalf("resume with no active epoch: %v", err)
	}
	if s.State() != StatePlaying {
		t.Fatalf("state = %s, want Playing", s.State())
	}
}
