package drm

import (
	"errors"
	"testing"
	"time"
)

func TestStaleKeyRejectedOnNewEpochSample(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base

	armEpoch(t, s, 1, kid(1), now)
	armEpoch(t, s, 2, kid(2), now)

	// Epoch 2 sample still tagged with epoch 1's key ID (reordered PSSH /
	// stale buffer metadata): must never fall back to the old key.
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 2, KeyID: kid(1)}, now)
	if !errors.Is(err, ErrStaleKey) {
		t.Fatalf("err = %v, want ErrStaleKey", err)
	}

	// Correct epoch 2 key works.
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 2, KeyID: kid(2)}, now); err != nil {
		t.Fatalf("correct key rejected: %v", err)
	}

	// Old key on an even newer epoch while only epoch 2 is armed.
	err = s.SubmitSample(Sample{Sequence: 1, Epoch: 2, KeyID: kid(1)}, now)
	if !errors.Is(err, ErrStaleKey) {
		t.Fatalf("err = %v, want ErrStaleKey", err)
	}
}

func TestUnknownEpochSampleRejected(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	err := s.SubmitSample(Sample{Sequence: 0, Epoch: 99, KeyID: kid(9)}, base)
	if !errors.Is(err, ErrUnknownEpoch) {
		t.Fatalf("err = %v, want ErrUnknownEpoch", err)
	}
}

func TestAnnouncementOrderingEnforced(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if err := s.AnnounceRotation(2); err != nil {
		t.Fatal(err)
	}
	if err := s.AnnounceRotation(2); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("dup announcement err = %v, want ErrOutOfOrder", err)
	}
	if err := s.AnnounceRotation(1); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("backward announcement err = %v, want ErrOutOfOrder", err)
	}
	// Data-plane traffic for epoch 1 is still reconciled even though the
	// announcement skipped it.
	if err := s.ObserveSampleGroup(SampleGroup{Epoch: 1, KeyID: kid(1)}); err != nil {
		t.Fatalf("data plane for unannounced epoch: %v", err)
	}
}

func TestKeyReuseAcrossEpochsRejected(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if err := s.ObservePSSH(1, psshWith(kid(1))); err != nil {
		t.Fatal(err)
	}
	err := s.ObservePSSH(2, psshWith(kid(1)))
	if !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("key reuse err = %v, want ErrKeyMismatch", err)
	}
	err = s.InstallLicense(licenseFor(2, kid(1), base, time.Hour))
	if !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("license key reuse err = %v, want ErrKeyMismatch", err)
	}
}

func TestSequenceMonotonicPerEpoch(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	armEpoch(t, s, 1, kid(1), now)

	if err := s.SubmitSample(Sample{Sequence: 5, Epoch: 1, KeyID: kid(1)}, now); err != nil {
		t.Fatal(err)
	}
	err := s.SubmitSample(Sample{Sequence: 5, Epoch: 1, KeyID: kid(1)}, now)
	if !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("dup seq err = %v, want ErrOutOfOrder", err)
	}
	err = s.SubmitSample(Sample{Sequence: 4, Epoch: 1, KeyID: kid(1)}, now)
	if !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("regress err = %v, want ErrOutOfOrder", err)
	}
	// Sequences reset per epoch, so 0 in the new epoch is fine.
	armEpoch(t, s, 2, kid(2), now)
	if err := s.SubmitSample(Sample{Sequence: 0, Epoch: 2, KeyID: kid(2)}, now); err != nil {
		t.Fatalf("new epoch seq 0: %v", err)
	}
}

func TestLicenseValidityWindow(t *testing.T) {
	lic := licenseFor(1, kid(1), base, time.Hour)
	if lic.ValidAt(base.Add(-time.Second)) {
		t.Fatal("license valid before NotBefore")
	}
	if !lic.ValidAt(base) {
		t.Fatal("license invalid at NotBefore")
	}
	if lic.ValidAt(base.Add(time.Hour)) {
		t.Fatal("license valid at/after NotAfter")
	}
	if !lic.ValidAt(base.Add(time.Hour - time.Second)) {
		t.Fatal("license invalid inside window")
	}
}
