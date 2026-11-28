package spatial

// Thresholds are the per-object acceptance tolerances.
type Thresholds struct {
	// MaxAngleDeg is the largest angular error between the rendered
	// phantom position and the authored target that still counts as
	// "landed at target".
	MaxAngleDeg float64 `json:"maxAngleDeg"`
	// MaxDistErrM bounds the radial distance error in metres.
	MaxDistErrM float64 `json:"maxDistErrM"`
	// MaxSPLErrDB bounds the sound pressure level error in decibels.
	MaxSPLErrDB float64 `json:"maxSplErrDb"`
	// AudibleSPLDB is the floor below which an object is inaudible.
	AudibleSPLDB float64 `json:"audibleSplDb"`
	// MinWeight is the lowest per-speaker contribution weight that is
	// treated as carrying signal when reconstructing the phantom position.
	MinWeight float64 `json:"minWeight"`
}

// DefaultThresholds returns sensible acceptance tolerances.
func DefaultThresholds() Thresholds {
	return Thresholds{
		MaxAngleDeg:  15,
		MaxDistErrM:  0.5,
		MaxSPLErrDB:  2.0,
		AudibleSPLDB: 0.0,
		MinWeight:    1e-4,
	}
}

func (t *Thresholds) withDefaults() {
	def := DefaultThresholds()
	if t.MaxAngleDeg == 0 {
		t.MaxAngleDeg = def.MaxAngleDeg
	}
	if t.MaxDistErrM == 0 {
		t.MaxDistErrM = def.MaxDistErrM
	}
	if t.MaxSPLErrDB == 0 {
		t.MaxSPLErrDB = def.MaxSPLErrDB
	}
	if t.AudibleSPLDB == 0 {
		t.AudibleSPLDB = def.AudibleSPLDB
	}
	if t.MinWeight == 0 {
		t.MinWeight = def.MinWeight
	}
}
