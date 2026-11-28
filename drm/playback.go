package drm

import (
	"fmt"
	"time"
)

// Start moves the session from Idle to Playing.
func (s *Session) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	if s.state != StateIdle {
		return fmt.Errorf("Start called from %s: %w", s.state, ErrSessionNotPlaying)
	}
	s.state = StatePlaying
	return nil
}

// Pause suspends playback and records the wall-clock instant. Licenses whose
// NotAfter elapses while paused are not silently reused on resume.
func (s *Session) Pause(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	if s.state != StatePlaying {
		return fmt.Errorf("Pause called from %s: %w", s.state, ErrSessionNotPlaying)
	}
	s.state = StatePaused
	s.pausedAt = now
	return nil
}

// Resume re-enters Playing only after re-validating the active epoch license
// against now. If that license expired (or became invalid) during the pause,
// the session stays Paused and ErrLicenseExpired is returned; a renewed
// license must be installed before Resume can succeed. Epochs that were never
// armed require no clock check here and are rejected later at the gate.
func (s *Session) Resume(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateStopped {
		return ErrStopped
	}
	if s.state != StatePaused {
		return fmt.Errorf("Resume called from %s: %w", s.state, ErrSessionNotPlaying)
	}
	if s.active != 0 {
		e := s.epochs[s.active]
		if e != nil && e.license != nil && !e.license.ValidAt(now) {
			s.resumeAt = now
			return fmt.Errorf("epoch %d license invalid at resume: %w",
				s.active, ErrLicenseExpired)
		}
	}
	s.state = StatePlaying
	s.resumeAt = now
	return nil
}

// Stop terminates the session permanently; every further call is rejected.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = StateStopped
}

// SubmitSample is the decryption gate. It authorizes decryption of one sample
// but never touches the payload: callers perform the actual AES-CTR/CBC
// transform only after a nil error.
//
// The gate enforces, in order:
//  1. the session is Playing;
//  2. the sample's epoch is known and its sequence is monotonic;
//  3. the sample's key ID is bound to exactly this epoch (a key bound to an
//     older epoch is ErrStaleKey, any other mismatch is ErrKeyMismatch);
//  4. the epoch's PSSH and sample group have both been observed;
//  5. a license for the exact epoch key exists and is valid at now.
func (s *Session) SubmitSample(sample Sample, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkPlayback(); err != nil {
		return err
	}
	e := s.epochs[sample.Epoch]
	if e == nil {
		return fmt.Errorf("sample seq %d references unseen epoch %d: %w",
			sample.Sequence, sample.Epoch, ErrUnknownEpoch)
	}
	if e.hasSeq && sample.Sequence <= e.lastSeq {
		return fmt.Errorf("sample seq %d reuses/regresses from %d in epoch %d: %w",
			sample.Sequence, e.lastSeq, sample.Epoch, ErrOutOfOrder)
	}
	if err := s.checkSampleKey(e, sample); err != nil {
		return err
	}
	if e.pssh == nil {
		return fmt.Errorf("epoch %d sample seq %d: %w",
			sample.Epoch, sample.Sequence, ErrPSSHNotReady)
	}
	if e.group == nil {
		return fmt.Errorf("epoch %d sample seq %d: %w",
			sample.Epoch, sample.Sequence, ErrSampleGroupNotReady)
	}
	if e.license == nil {
		return fmt.Errorf("epoch %d sample seq %d: %w",
			sample.Epoch, sample.Sequence, ErrLicenseMissing)
	}
	if !e.license.ValidAt(now) {
		return fmt.Errorf("epoch %d license not valid at %s: %w",
			sample.Epoch, now.Format(time.RFC3339), ErrLicenseExpired)
	}

	e.lastSeq = sample.Sequence
	e.hasSeq = true
	if sample.Epoch > s.active {
		s.active = sample.Epoch
	}
	return nil
}

// checkSampleKey enforces the strict one-key-per-epoch binding. The important
// case is a sample from a new epoch still carrying the previous epoch's key ID
// (PSSH/sample-group reordering or stale buffer metadata): it fails with
// ErrStaleKey instead of silently decrypting with the old key.
func (s *Session) checkSampleKey(e *epochState, sample Sample) error {
	if bound, ok := s.keyBind[sample.KeyID]; ok && bound != sample.Epoch {
		if bound < sample.Epoch {
			return fmt.Errorf("epoch %d sample seq %d uses key of older epoch %d: %w",
				sample.Epoch, sample.Sequence, bound, ErrStaleKey)
		}
		return fmt.Errorf("epoch %d sample seq %d uses key bound to epoch %d: %w",
			sample.Epoch, sample.Sequence, bound, ErrKeyMismatch)
	}
	if e.hasKey && e.keyID != sample.KeyID {
		return fmt.Errorf("epoch %d expects key %x, sample seq %d carries %x: %w",
			e.epoch, e.keyID, sample.Sequence, sample.KeyID, ErrKeyMismatch)
	}
	return nil
}
