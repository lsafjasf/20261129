package drm

import "time"

// KeyID identifies a content encryption key (128-bit UUID as used in a
// PSSH box / cenc:default_KID).
type KeyID [16]byte

// EpochID identifies a license epoch. Each key rotation produces a new epoch
// with a fresh key ID. Epoch zero is reserved for "no epoch yet".
type EpochID uint64

// PlaybackState is the lifecycle state of the playback session.
type PlaybackState uint8

const (
	StateIdle PlaybackState = iota
	StatePlaying
	StatePaused
	StateStopped
)

func (s PlaybackState) String() string {
	switch s {
	case StateIdle:
		return "Idle"
	case StatePlaying:
		return "Playing"
	case StatePaused:
		return "Paused"
	case StateStopped:
		return "Stopped"
	default:
		return "Unknown"
	}
}

// License is a delivered content key license with an absolute validity window.
// The actual key bytes are intentionally opaque to the state machine; the
// engine only governs when their use is permitted.
type License struct {
	Epoch     EpochID
	KeyID     KeyID
	NotBefore time.Time
	NotAfter  time.Time
}

// ValidAt reports whether the license may be used at instant now.
func (l License) ValidAt(now time.Time) bool {
	return !now.Before(l.NotBefore) && now.Before(l.NotAfter)
}

// PSSHBox is a Protection System Specific Header observed in the stream,
// bound to the rotation epoch that introduced it.
type PSSHBox struct {
	SystemID [16]byte
	KeyIDs   []KeyID
	Raw      []byte
}

// psshObservation records the data-plane arrival of a PSSH box.
type psshObservation struct {
	epoch EpochID
	box   PSSHBox
}

// SampleGroup is the SGPD/SBGP description mapping samples of one epoch to the
// key that protects them.
type SampleGroup struct {
	Epoch EpochID
	KeyID KeyID
}

// Sample is a single encrypted media fragment offered for decryption.
type Sample struct {
	Sequence uint64
	Epoch    EpochID
	KeyID    KeyID
	// Encrypted payload; the state machine never inspects its contents.
	Ciphertext []byte
	IV         []byte
}

// EpochPhase is the reconciliation phase of one license epoch, derived from
// which of the three planes (PSSH / sample group / license) have arrived.
type EpochPhase uint8

const (
	// PhaseEmpty: nothing observed for the epoch yet.
	PhaseEmpty EpochPhase = iota
	// PhasePSSHOnly: PSSH observed, waiting for sample group and license.
	PhasePSSHOnly
	// PhaseGroupOnly: sample group observed, waiting for PSSH and license
	// (out-of-order arrival of the data plane).
	PhaseGroupOnly
	// PhaseSignaling: both PSSH and sample group observed, waiting for license.
	PhaseSignaling
	// PhaseArmed: all three planes reconciled; samples may be decrypted.
	PhaseArmed
	// PhaseExpired: the armed license has left its validity window.
	PhaseExpired
)

func (p EpochPhase) String() string {
	switch p {
	case PhaseEmpty:
		return "Empty"
	case PhasePSSHOnly:
		return "PSSHOnly"
	case PhaseGroupOnly:
		return "GroupOnly"
	case PhaseSignaling:
		return "Signaling"
	case PhaseArmed:
		return "Armed"
	case PhaseExpired:
		return "Expired"
	default:
		return "Unknown"
	}
}

// epochState holds the per-epoch reconciliation bookkeeping.
type epochState struct {
	epoch   EpochID
	keyID   KeyID
	hasKey  bool
	pssh    *psshObservation
	group   *SampleGroup
	license *License
	// lastSeq is the highest sample sequence accepted for this epoch.
	lastSeq uint64
	hasSeq  bool
}

// armed reports whether all three planes are present and consistent.
func (e *epochState) armed() bool {
	return e.pssh != nil && e.group != nil && e.license != nil
}

// phaseAt derives the externally visible phase at instant now.
func (e *epochState) phaseAt(now time.Time) EpochPhase {
	switch {
	case e.armed() && e.license.ValidAt(now):
		return PhaseArmed
	case e.armed():
		return PhaseExpired
	case e.pssh != nil && e.group != nil:
		return PhaseSignaling
	case e.pssh != nil:
		return PhasePSSHOnly
	case e.group != nil:
		return PhaseGroupOnly
	default:
		return PhaseEmpty
	}
}

// EpochSnapshot is an immutable view of one epoch, returned by Snapshot.
type EpochSnapshot struct {
	Epoch       EpochID
	KeyID       KeyID
	Phase       EpochPhase
	HasPSSH     bool
	HasGroup    bool
	HasLicense  bool
	LicenseLive bool
	NotBefore   time.Time
	NotAfter    time.Time
}

// Snapshot is an immutable view of the whole session.
type Snapshot struct {
	Playback    PlaybackState
	ActiveEpoch EpochID
	Epochs      []EpochSnapshot
	KeyToEpoch  map[KeyID]EpochID
	PausedAt    time.Time
	ResumeAt    time.Time
}
