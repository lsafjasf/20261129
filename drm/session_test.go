package drm

import (
	"errors"
	"testing"
	"time"
)

var base = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

func kid(b byte) KeyID {
	var k KeyID
	for i := range k {
		k[i] = b
	}
	return k
}

func licenseFor(epoch EpochID, kid KeyID, start time.Time, ttl time.Duration) License {
	return License{
		Epoch:     epoch,
		KeyID:     kid,
		NotBefore: start,
		NotAfter:  start.Add(ttl),
	}
}

func psshWith(kids ...KeyID) PSSHBox {
	return PSSHBox{KeyIDs: kids, Raw: []byte("pssh-box")}
}

// armEpoch feeds all three planes for epoch and asserts the resulting phase.
func armEpoch(t *testing.T, s *Session, epoch EpochID, k KeyID, now time.Time) {
	t.Helper()
	if err := s.AnnounceRotation(epoch); err != nil {
		t.Fatalf("AnnounceRotation(%d): %v", epoch, err)
	}
	if err := s.ObservePSSH(epoch, psshWith(k)); err != nil {
		t.Fatalf("ObservePSSH(%d): %v", epoch, err)
	}
	if err := s.ObserveSampleGroup(SampleGroup{Epoch: epoch, KeyID: k}); err != nil {
		t.Fatalf("ObserveSampleGroup(%d): %v", epoch, err)
	}
	if err := s.InstallLicense(licenseFor(epoch, k, now.Add(-time.Minute), time.Hour)); err != nil {
		t.Fatalf("InstallLicense(%d): %v", epoch, err)
	}
	if phase := s.PhaseAt(epoch, now); phase != PhaseArmed {
		t.Fatalf("epoch %d phase = %s, want Armed", epoch, phase)
	}
}

func TestHappyPathRotationAndArming(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base

	armEpoch(t, s, 1, kid(1), now)
	armEpoch(t, s, 2, kid(2), now)

	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: kid(1)}, now); err != nil {
		t.Fatalf("epoch 1 sample: %v", err)
	}
	if err := s.SubmitSample(Sample{Sequence: 1, Epoch: 1, KeyID: kid(1)}, now); err != nil {
		t.Fatalf("epoch 1 sample 1: %v", err)
	}
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 2, KeyID: kid(2)}, now); err != nil {
		t.Fatalf("epoch 2 sample: %v", err)
	}
	if got := s.ActiveEpoch(); got != 2 {
		t.Fatalf("active epoch = %d, want 2", got)
	}
}

func TestArmingRequiresAllThreePlanes(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	k := kid(7)

	if err := s.ObservePSSH(1, psshWith(k)); err != nil {
		t.Fatal(err)
	}
	if phase := s.PhaseAt(1, now); phase != PhasePSSHOnly {
		t.Fatalf("phase = %s, want PSSHOnly", phase)
	}
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: k}, now)
	if !errors.Is(err, ErrSampleGroupNotReady) {
		t.Fatalf("err = %v, want ErrSampleGroupNotReady", err)
	}

	if err := s.ObserveSampleGroup(SampleGroup{Epoch: 1, KeyID: k}); err != nil {
		t.Fatal(err)
	}
	if phase := s.PhaseAt(1, now); phase != PhaseSignaling {
		t.Fatalf("phase = %s, want Signaling", phase)
	}
	err = s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: k}, now)
	if !errors.Is(err, ErrLicenseMissing) {
		t.Fatalf("err = %v, want ErrLicenseMissing", err)
	}

	if err := s.InstallLicense(licenseFor(1, k, now.Add(-time.Minute), time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: k}, now); err != nil {
		t.Fatalf("armed sample: %v", err)
	}
}

func TestGroupBeforePSSHReconciles(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	k := kid(3)

	// Data plane reordering: SGPD/SBGP group lands before the PSSH box.
	if err := s.ObserveSampleGroup(SampleGroup{Epoch: 1, KeyID: k}); err != nil {
		t.Fatal(err)
	}
	if phase := s.PhaseAt(1, now); phase != PhaseGroupOnly {
		t.Fatalf("phase = %s, want GroupOnly", phase)
	}
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: k}, now)
	if !errors.Is(err, ErrPSSHNotReady) {
		t.Fatalf("err = %v, want ErrPSSHNotReady", err)
	}

	// Announcement then PSSH catch up; license completes the epoch.
	if err := s.AnnounceRotation(1); err != nil {
		t.Fatal(err)
	}
	if err := s.ObservePSSH(1, psshWith(k)); err != nil {
		t.Fatal(err)
	}
	if err := s.InstallLicense(licenseFor(1, k, now.Add(-time.Minute), time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 1, KeyID: k}, now); err != nil {
		t.Fatalf("reconciled sample: %v", err)
	}
}
