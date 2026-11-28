package drm

import "time"

// PhaseAt reports the reconciliation phase of epoch at instant now. An
// unknown epoch reports PhaseEmpty without creating any bookkeeping.
func (s *Session) PhaseAt(epoch EpochID, now time.Time) EpochPhase {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.epochs[epoch]; e != nil {
		return e.phaseAt(now)
	}
	return PhaseEmpty
}

// ActiveEpoch returns the most recently observed sample epoch (zero before
// any sample has been accepted).
func (s *Session) ActiveEpoch() EpochID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// State returns the current playback lifecycle state.
func (s *Session) State() PlaybackState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Snapshot returns a point-in-time, detached copy of the session state.
func (s *Session) Snapshot(now time.Time) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	snap := Snapshot{
		Playback:    s.state,
		ActiveEpoch: s.active,
		KeyToEpoch:  make(map[KeyID]EpochID, len(s.keyBind)),
		PausedAt:    s.pausedAt,
		ResumeAt:    s.resumeAt,
	}
	for kid, epoch := range s.keyBind {
		snap.KeyToEpoch[kid] = epoch
	}
	for _, e := range s.epochs {
		es := EpochSnapshot{
			Epoch:      e.epoch,
			KeyID:      e.keyID,
			Phase:      e.phaseAt(now),
			HasPSSH:    e.pssh != nil,
			HasGroup:   e.group != nil,
			HasLicense: e.license != nil,
		}
		if e.license != nil {
			es.LicenseLive = e.license.ValidAt(now)
			es.NotBefore = e.license.NotBefore
			es.NotAfter = e.license.NotAfter
		}
		snap.Epochs = append(snap.Epochs, es)
	}
	return snap
}
