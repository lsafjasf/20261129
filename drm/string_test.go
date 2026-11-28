package drm

import "testing"

func TestStringers(t *testing.T) {
	states := map[PlaybackState]string{
		StateIdle:         "Idle",
		StatePlaying:      "Playing",
		StatePaused:       "Paused",
		StateStopped:      "Stopped",
		PlaybackState(99): "Unknown",
	}
	for state, want := range states {
		if got := state.String(); got != want {
			t.Errorf("PlaybackState(%d).String() = %q, want %q", state, got, want)
		}
	}

	phases := map[EpochPhase]string{
		PhaseEmpty:     "Empty",
		PhasePSSHOnly:  "PSSHOnly",
		PhaseGroupOnly: "GroupOnly",
		PhaseSignaling: "Signaling",
		PhaseArmed:     "Armed",
		PhaseExpired:   "Expired",
		EpochPhase(99): "Unknown",
	}
	for phase, want := range phases {
		if got := phase.String(); got != want {
			t.Errorf("EpochPhase(%d).String() = %q, want %q", phase, got, want)
		}
	}
}
