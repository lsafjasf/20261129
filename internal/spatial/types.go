package spatial

// Vec3 is a cartesian coordinate in metres relative to the listening
// position, which sits at the origin.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// Speaker describes one physical channel in a layout.
type Speaker struct {
	ID     string  `json:"id"`
	Pos    Vec3    `json:"pos"`
	Layer  string  `json:"layer"` // top, middle, bottom
	Active bool    `json:"active"`
	GainDB float64 `json:"gainDb"`
}

// Layout is one named set of speaker coordinates.
type Layout struct {
	Name     string    `json:"name"`
	Speakers []Speaker `json:"speakers"`
}

// ExpectedObject is the authored target for a single audio object.
type ExpectedObject struct {
	ID        string  `json:"id"`
	Target    Vec3    `json:"target"`
	GainDB    float64 `json:"gainDb"`   // authored object gain
	SPLDB     float64 `json:"splDb"`    // expected SPL at reference distance
	RefDist   float64 `json:"refDist"`  // reference distance for SPL, metres
	MinLayer  string  `json:"minLayer"` // lowest acceptable rendered layer
	Preferred string  `json:"preferredLayer"`
}

// Contribution is the energy one speaker receives for an object.
type Contribution struct {
	SpeakerID string  `json:"speakerId"`
	Weight    float64 `json:"weight"` // linear amplitude weight, 0..1
}

// RenderedObject is the measured render output for one object under one layout.
type RenderedObject struct {
	ObjectID      string         `json:"objectId"`
	LayoutName    string         `json:"layoutName"`
	Contributions []Contribution `json:"contributions"`
	LayerUsed     string         `json:"layerUsed"`
	Degraded      bool           `json:"degraded"`
	DegradeReason string         `json:"degradeReason,omitempty"`
	MeasuredSPL   float64        `json:"measuredSplDb"`
}

// Case bundles every layout and every object for one acceptance run.
type Case struct {
	Thresholds Thresholds       `json:"thresholds"`
	Layouts    []Layout         `json:"layouts"`
	Expected   []ExpectedObject `json:"expected"`
	Rendered   []RenderedObject `json:"rendered"`
	// ReferenceTotalSPLDB is the aggregate loudness the legacy rule
	// compared against. Optional: when zero the loudness-only check
	// derives the reference from the expected objects.
	ReferenceTotalSPLDB float64 `json:"referenceTotalSplDb,omitempty"`
}
