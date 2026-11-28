// Package drm implements a state machine for live content key rotation.
//
// During a live stream the three DRM planes can arrive in any order and are
// frequently reordered across segment boundaries:
//
//   - control plane: rotation announcements (epoch n -> epoch n+1) and the
//     license/key response from the license server;
//   - PSSH plane: Protection System Specific Header boxes carried in the
//     media container;
//   - sample group plane: SGPD/SBGP groups that bind individual samples to a
//     key ID.
//
// The Session reconciles those planes into per-epoch state and only arms an
// epoch once all three are present and mutually consistent. A sample is
// accepted for decryption only when its exact (epoch, key ID) pair is armed
// with a currently valid license; an older key can never be used on a newer
// sample. Pause/resume re-validates the license clock, so an expiration that
// elapsed while paused blocks playback until a fresh license is installed.
package drm

import (
	"fmt"
	"sync"
	"time"
)

// Session is a concurrency-safe live DRM session.
//
// All time-sensitive calls take an explicit clock value instead of reading
// time.Now directly, which keeps rotation and expiry behavior deterministic
// and testable.
type Session struct {
	mu sync.Mutex

	state   PlaybackState
	epochs  map[EpochID]*epochState
	keyBind map[KeyID]EpochID

	// announced is the highest epoch advertised by the control plane.
	announced EpochID
	// active is the epoch of the most recently observed/newest sample.
	active EpochID

	pausedAt time.Time
	resumeAt time.Time
}

// NewSession creates an Idle session with no known epochs.
func NewSession() *Session {
	return &Session{
		state:   StateIdle,
		epochs:  make(map[EpochID]*epochState),
		keyBind: make(map[KeyID]EpochID),
	}
}

// requireEpoch returns the bookkeeping for epoch, creating it on first touch.
// Data-plane inputs (PSSH, sample groups, licenses, samples) may reference an
// epoch before any control-plane announcement, so creation is permissive
// here; ordering is enforced only on the announcement channel.
func (s *Session) requireEpoch(epoch EpochID) (*epochState, error) {
	if epoch == 0 {
		return nil, fmt.Errorf("epoch 0 is reserved: %w", ErrOutOfOrder)
	}
	e := s.epochs[epoch]
	if e == nil {
		e = &epochState{epoch: epoch}
		s.epochs[epoch] = e
	}
	return e, nil
}

// bindKey records the key ID -> epoch binding and verifies that a key ID is
// never silently reused across epochs.
func (s *Session) bindKey(e *epochState, kid KeyID) error {
	if bound, ok := s.keyBind[kid]; ok && bound != e.epoch {
		return fmt.Errorf("key %x already bound to epoch %d, cannot reuse in epoch %d: %w",
			kid, bound, e.epoch, ErrKeyMismatch)
	}
	if e.hasKey && e.keyID != kid {
		return fmt.Errorf("epoch %d already uses key %x, refusing key %x: %w",
			e.epoch, e.keyID, kid, ErrKeyMismatch)
	}
	if !e.hasKey {
		e.hasKey = true
		e.keyID = kid
		s.keyBind[kid] = e.epoch
	}
	return nil
}

// checkPlayback rejects work that is impossible given the lifecycle state.
func (s *Session) checkPlayback() error {
	switch s.state {
	case StateStopped:
		return ErrStopped
	case StatePlaying:
		return nil
	default:
		return ErrSessionNotPlaying
	}
}
