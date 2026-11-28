package volcal

import "fmt"

// Problem is the JSON input for one lost-calibration recovery run.
//
// Marker positions are optional. When enough positioned markers are visible,
// each camera is solved directly against the marker reference frame. When they
// are absent, the solver reconstructs the marker cloud and camera rig from
// shared 2D observations instead.
type Problem struct {
	Markers         []MarkerInput `json:"markers"`
	Cameras         []CameraInput `json:"cameras"`
	Scale           *ScaleInput   `json:"scale,omitempty"`
	ReferenceCamera string        `json:"reference_camera,omitempty"`
	Options         Options       `json:"options,omitempty"`
}

// MarkerInput describes a physical marker or feature point.
type MarkerInput struct {
	ID       string  `json:"id"`
	Symbol   string  `json:"symbol,omitempty"`
	Position *Vec3   `json:"position,omitempty"`
	Normal   *Vec3   `json:"normal,omitempty"`
	Size     float64 `json:"size,omitempty"`
	// Symmetry is the marker's own rotational symmetry order around Normal.
	// Values <= 1 mean no rotational symmetry was declared.
	Symmetry int `json:"symmetry,omitempty"`
}

// CameraInput contains one frame's marker observations.
type CameraInput struct {
	ID               string           `json:"id"`
	Width            int              `json:"width,omitempty"`
	Height           int              `json:"height,omitempty"`
	Intrinsics       *IntrinsicsInput `json:"intrinsics,omitempty"`
	HorizontalFOVDeg float64          `json:"horizontal_fov_deg,omitempty"`
	Observations     []Observation    `json:"observations"`
}

// IntrinsicsInput uses the pinhole model. CX/CY default to the image centre.
// FX/FY must be supplied unless HorizontalFOVDeg is used.
type IntrinsicsInput struct {
	FX               float64 `json:"fx"`
	FY               float64 `json:"fy"`
	CX               float64 `json:"cx,omitempty"`
	CY               float64 `json:"cy,omitempty"`
	HorizontalFOVDeg float64 `json:"horizontal_fov_deg,omitempty"`
}

// Observation is a detected marker centre in pixels. Mirrored/Symbol are
// optional evidence from the detector; they let the solver detect a mirrored
// or polarity-flipped reading instead of silently trusting the marker ID.
type Observation struct {
	Marker     string  `json:"marker"`
	U          float64 `json:"u"`
	V          float64 `json:"v"`
	Confidence float64 `json:"confidence,omitempty"`
	Mirrored   bool    `json:"mirrored,omitempty"`
	Symbol     string  `json:"symbol,omitempty"`
}

// ScaleInput fixes the otherwise arbitrary reconstruction scale.
//
// The preferred form is marker_distance with two markers that are also
// visible in the images:
//
//	{"type":"marker_distance","marker_a":"A","marker_b":"B","meters":0.25}
//
// meters_per_unit is useful when marker positions are already expressed in a
// known unit that is not metres.
type ScaleInput struct {
	Type          string  `json:"type,omitempty"`
	MarkerA       string  `json:"marker_a,omitempty"`
	MarkerB       string  `json:"marker_b,omitempty"`
	Meters        float64 `json:"meters,omitempty"`
	KnownDistance float64 `json:"known_distance,omitempty"`
	MetersPerUnit float64 `json:"meters_per_unit,omitempty"`
}

// Options controls tolerances. Zero values are replaced by defaults.
type Options struct {
	MinObservations       int     `json:"min_observations,omitempty"`
	ReprojectionTolerance float64 `json:"reprojection_tolerance_px,omitempty"`
	AmbiguityErrorRatio   float64 `json:"ambiguity_error_ratio,omitempty"`
	AmbiguityAngleDeg     float64 `json:"ambiguity_angle_deg,omitempty"`
	AmbiguityTranslation  float64 `json:"ambiguity_translation_ratio,omitempty"`
	PlanarityTolerance    float64 `json:"planarity_tolerance,omitempty"`
	MaxIterations         int     `json:"max_iterations,omitempty"`
	OutlierTolerance      float64 `json:"outlier_tolerance_px,omitempty"`
	MinBaselineRatio      float64 `json:"min_baseline_ratio,omitempty"`
}

func (o Options) withDefaults() Options {
	if o.MinObservations <= 0 {
		o.MinObservations = 4
	}
	if o.ReprojectionTolerance <= 0 {
		o.ReprojectionTolerance = 3
	}
	if o.AmbiguityErrorRatio <= 0 {
		o.AmbiguityErrorRatio = 1.35
	}
	if o.AmbiguityAngleDeg <= 0 {
		o.AmbiguityAngleDeg = 2
	}
	if o.AmbiguityTranslation <= 0 {
		o.AmbiguityTranslation = 0.02
	}
	if o.PlanarityTolerance <= 0 {
		o.PlanarityTolerance = 1e-5
	}
	if o.MaxIterations <= 0 {
		o.MaxIterations = 80
	}
	if o.OutlierTolerance <= 0 {
		o.OutlierTolerance = 3
	}
	if o.MinBaselineRatio <= 0 {
		o.MinBaselineRatio = 0.005
	}
	return o
}

// Intrinsics is the resolved pinhole camera model.
type Intrinsics struct {
	FX     float64 `json:"fx"`
	FY     float64 `json:"fy"`
	CX     float64 `json:"cx"`
	CY     float64 `json:"cy"`
	Source string  `json:"source"`
}

func (k Intrinsics) normalized(p Vec2) (Vec3, bool) {
	x := (p.X - k.CX) / k.FX
	y := (p.Y - k.CY) / k.FY
	v := Vec3{x, y, 1}
	return v, v.IsFinite()
}

func (k Intrinsics) project(p Vec3) (Vec2, bool) {
	if p.Z <= 1e-12 || !p.IsFinite() {
		return Vec2{}, false
	}
	return Vec2{k.FX*p.X/p.Z + k.CX, k.FY*p.Y/p.Z + k.CY}, true
}

// Pose is camera-to-world: X_world = Rotation * X_camera + Center.
type Pose struct {
	Rotation Quat `json:"rotation_quaternion"`
	Center   Vec3 `json:"center"`
}

func (p Pose) cameraPoint(world Vec3) Vec3 {
	return p.Rotation.Conjugate().Rotate(world.Sub(p.Center))
}

func (p Pose) valid() bool {
	return p.Rotation.IsFinite() && p.Center.IsFinite()
}

// RelativePose maps reference-camera coordinates into this camera's
// coordinates: X_camera = Rotation * X_reference + Translation.
type RelativePose struct {
	ReferenceCamera string `json:"reference_camera"`
	Rotation        Quat   `json:"rotation_quaternion"`
	Translation     Vec3   `json:"translation"`
}

// PoseCandidate is one locally optimal interpretation. Candidates are kept
// even when they lose, so a reviewer can inspect the ambiguity.
type PoseCandidate struct {
	ID            string  `json:"id"`
	Source        string  `json:"source"`
	Pose          Pose    `json:"pose"`
	RMSPX         float64 `json:"rms_px"`
	MaxPX         float64 `json:"max_px"`
	InlierCount   int     `json:"inlier_count"`
	PositiveDepth int     `json:"positive_depth_count"`
	Plausible     bool    `json:"plausible"`
	ChiSquare     float64 `json:"chi_square"`
}

// Ambiguity records why a camera was not declared unique.
type Ambiguity struct {
	Kind       string   `json:"kind"`
	Message    string   `json:"message"`
	Blocking   bool     `json:"blocking"`
	Candidates []string `json:"candidates,omitempty"`
	Markers    []string `json:"markers,omitempty"`
}

// ManualItem is never dropped: it names the camera/scale decision a human
// must make, together with the competing candidate IDs.
type ManualItem struct {
	Subject         string   `json:"subject"`
	CameraID        string   `json:"camera_id,omitempty"`
	Reason          string   `json:"reason"`
	Detail          string   `json:"detail"`
	SuggestedAction string   `json:"suggested_action"`
	Candidates      []string `json:"candidates,omitempty"`
}

type CameraStatus string

const (
	StatusCalibrated   CameraStatus = "calibrated"
	StatusManualReview CameraStatus = "manual_review"
)

// CameraResult always contains an entry for every input camera.
type CameraResult struct {
	ID               string          `json:"id"`
	Status           CameraStatus    `json:"status"`
	Intrinsics       *Intrinsics     `json:"intrinsics,omitempty"`
	Pose             *Pose           `json:"pose,omitempty"`
	Relative         *RelativePose   `json:"relative_to_reference,omitempty"`
	ObservationCount int             `json:"observation_count"`
	UsedMarkers      []string        `json:"used_markers,omitempty"`
	RMSPX            float64         `json:"rms_px,omitempty"`
	Candidates       []PoseCandidate `json:"candidates,omitempty"`
	Ambiguities      []Ambiguity     `json:"ambiguities,omitempty"`
}

type ScaleResult struct {
	Status         string   `json:"status"`
	Mode           string   `json:"mode"`
	FactorToMeters *float64 `json:"factor_to_meters,omitempty"`
	EstimatedValue *float64 `json:"estimated_distance,omitempty"`
	MarkerA        string   `json:"marker_a,omitempty"`
	MarkerB        string   `json:"marker_b,omitempty"`
	Gauge          string   `json:"gauge"`
	Detail         string   `json:"detail"`
}

type ReconstructedMarker struct {
	ID       string `json:"id"`
	Position Vec3   `json:"position"`
	Views    int    `json:"views,omitempty"`
}

type Summary struct {
	CameraCount     int `json:"camera_count"`
	Calibrated      int `json:"calibrated"`
	ManualReview    int `json:"manual_review"`
	Ambiguous       int `json:"ambiguous"`
	ManualItemCount int `json:"manual_item_count"`
}

// Result is intentionally lossless about unresolved decisions.
type Result struct {
	Cameras              []CameraResult        `json:"cameras"`
	ManualQueue          []ManualItem          `json:"manual_queue"`
	Scale                ScaleResult           `json:"scale"`
	ReferenceCamera      string                `json:"reference_camera,omitempty"`
	ReconstructedMarkers []ReconstructedMarker `json:"reconstructed_markers,omitempty"`
	Summary              Summary               `json:"summary"`
	Warnings             []string              `json:"warnings,omitempty"`
}

func manualItem(cameraID, reason, detail, action string, candidates []string) ManualItem {
	return ManualItem{
		Subject:         cameraID,
		CameraID:        cameraID,
		Reason:          reason,
		Detail:          detail,
		SuggestedAction: action,
		Candidates:      append([]string(nil), candidates...),
	}
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func (r *Result) reconstructedMarkers() map[string]Vec3 {
	out := make(map[string]Vec3, len(r.ReconstructedMarkers))
	for _, m := range r.ReconstructedMarkers {
		out[m.ID] = m.Position
	}
	return out
}

func validateProblem(p *Problem) error {
	if len(p.Cameras) == 0 {
		return fmt.Errorf("no cameras supplied")
	}
	ids := make(map[string]bool)
	for i := range p.Cameras {
		c := &p.Cameras[i]
		if c.ID == "" {
			c.ID = fmt.Sprintf("cam%d", i)
		}
		if ids[c.ID] {
			return fmt.Errorf("duplicate camera id %q", c.ID)
		}
		ids[c.ID] = true
	}
	return nil
}
