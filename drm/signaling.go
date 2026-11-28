package drm

import "fmt"

// AnnounceRotation processes a control-plane announcement that playback is
// moving to nextEpoch. Announcements must be strictly increasing; data-plane
// observations for an epoch may legitimately arrive before its announcement
// (reordering), but the announcement itself cannot skip or go backwards.
func (s *Session) AnnounceRotation(nextEpoch EpochID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	if nextEpoch <= s.announced {
		return fmt.Errorf("announced epoch %d after %d: %w",
			nextEpoch, s.announced, ErrOutOfOrder)
	}
	if _, err := s.requireEpoch(nextEpoch); err != nil {
		return err
	}
	s.announced = nextEpoch
	return nil
}

// ObservePSSH records a PSSH box observed in the media for epoch. The PSSH
// may arrive before or after the sample group; both orders are reconciled.
// Every key ID advertised in the box is bound to the epoch and cross-checked
// against any binding established earlier.
func (s *Session) ObservePSSH(epoch EpochID, box PSSHBox) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	e, err := s.requireEpoch(epoch)
	if err != nil {
		return err
	}
	for _, kid := range box.KeyIDs {
		if err := s.bindKey(e, kid); err != nil {
			return err
		}
	}
	e.pssh = &psshObservation{epoch: epoch, box: box}
	return nil
}

// ObserveSampleGroup records an SGPD/SBGP sample group mapping samples of
// epoch to keyID. A group observed before its PSSH is parked in PhaseGroupOnly
// until the PSSH catches up; it never causes a fallback to another epoch's key.
func (s *Session) ObserveSampleGroup(group SampleGroup) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	e, err := s.requireEpoch(group.Epoch)
	if err != nil {
		return err
	}
	if err := s.bindKey(e, group.KeyID); err != nil {
		return err
	}
	g := group
	e.group = &g
	return nil
}

// InstallLicense installs or renews a content key license. Reinstalling a
// license for the same (epoch, key ID) with a fresh validity window performs
// a renewal and can re-arm an expired epoch. A license whose key ID is already
// bound to another epoch is rejected.
func (s *Session) InstallLicense(lic License) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	if !lic.NotAfter.After(lic.NotBefore) {
		return fmt.Errorf("license for epoch %d has empty validity window: %w",
			lic.Epoch, ErrLicenseExpired)
	}
	e, err := s.requireEpoch(lic.Epoch)
	if err != nil {
		return err
	}
	if err := s.bindKey(e, lic.KeyID); err != nil {
		return err
	}
	e.license = &lic
	return nil
}
