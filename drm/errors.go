package drm

import "errors"

// Sentinel errors returned by the session state machine. Callers should use
// errors.Is to distinguish rejection reasons; messages may be wrapped with
// epoch/key context via fmt.Errorf("...: %w", err).
var (
	// ErrSessionNotPlaying is returned when a sample is submitted while the
	// session is Idle or Paused.
	ErrSessionNotPlaying = errors.New("drm: session is not in Playing state")

	// ErrStopped is returned after the session has been stopped.
	ErrStopped = errors.New("drm: session has been stopped")

	// ErrOutOfOrder is returned when a control-plane rotation announcement
	// skips or goes backwards relative to the announced epoch sequence.
	ErrOutOfOrder = errors.New("drm: epoch ordering violation")

	// ErrUnknownEpoch is returned when a sample references an epoch for which
	// no rotation announcement, PSSH, sample group or license was ever seen.
	ErrUnknownEpoch = errors.New("drm: unknown license epoch")

	// ErrPSSHNotReady is returned when the PSSH box for an epoch has not been
	// observed yet, so the key origin cannot be authenticated.
	ErrPSSHNotReady = errors.New("drm: pssh box not observed for epoch")

	// ErrSampleGroupNotReady is returned when the SGPD/SBGP sample group for
	// an epoch has not been observed yet, so samples cannot be mapped to keys.
	ErrSampleGroupNotReady = errors.New("drm: sample group not observed for epoch")

	// ErrLicenseMissing is returned when no license has been installed for the
	// epoch key.
	ErrLicenseMissing = errors.New("drm: no license installed for epoch key")

	// ErrLicenseExpired is returned when the installed license is outside its
	// validity window at the supplied clock time.
	ErrLicenseExpired = errors.New("drm: license expired or not yet valid")

	// ErrKeyMismatch is returned when a key ID is bound to a different epoch
	// than the one a sample or signaling message claims.
	ErrKeyMismatch = errors.New("drm: key id does not match epoch binding")
)

// ErrStaleKey is returned when a key from an older license epoch is presented
// for a sample that belongs to a newer epoch. Falling back to an older key is
// never allowed, even temporarily while new signaling is still in flight.
var ErrStaleKey = errors.New("drm: refusing to decrypt new sample with stale epoch key")
