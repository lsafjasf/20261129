package pcmatch

type Point struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Z     float64 `json:"z"`
	Index int     `json:"index"`
}

type VoxelKey struct {
	X int64
	Y int64
	Z int64
}

type Match struct {
	PrevIndex          int     `json:"prev_index"`
	CurrIndex          int     `json:"curr_index"`
	PrevX              float64 `json:"prev_x"`
	PrevY              float64 `json:"prev_y"`
	PrevZ              float64 `json:"prev_z"`
	CurrX              float64 `json:"curr_x"`
	CurrY              float64 `json:"curr_y"`
	CurrZ              float64 `json:"curr_z"`
	Distance           float64 `json:"distance"`
	DeltaX             float64 `json:"delta_x"`
	DeltaY             float64 `json:"delta_y"`
	DeltaZ             float64 `json:"delta_z"`
	Status             string  `json:"status"`
	ReprojectionError  float64 `json:"reprojection_error"`
	ReprojectionDeltaX float64 `json:"reprojection_delta_x"`
	ReprojectionDeltaY float64 `json:"reprojection_delta_y"`
	ReprojectionDeltaZ float64 `json:"reprojection_delta_z"`
}

type Event struct {
	Kind     string  `json:"kind"`
	Index    int     `json:"index"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Z        float64 `json:"z"`
	PairHint int     `json:"pair_hint"`
	Distance float64 `json:"distance"`
}

type Parameters struct {
	VoxelSize         float64 `json:"voxel_size"`
	MatchRadius       float64 `json:"match_radius"`
	TeleportThreshold float64 `json:"teleport_threshold"`
	TeleportRadius    float64 `json:"teleport_radius"`
	SampleSize        int     `json:"sample_size"`
	SampleSeed        int64   `json:"sample_seed"`
	HeatmapCell       float64 `json:"heatmap_cell"`
}

type Result struct {
	Matches        []Match     `json:"matches"`
	Events         []Event     `json:"events"`
	Parameters     Parameters  `json:"parameters"`
	PrevInputCount int         `json:"prev_input_count"`
	CurrInputCount int         `json:"curr_input_count"`
	PrevSampleSize int         `json:"prev_sample_size"`
	CurrSampleSize int         `json:"curr_sample_size"`
	ErrorGrid      []ErrorCell `json:"error_grid"`
	Statistics     Statistics  `json:"statistics"`
}

type ErrorCell struct {
	X     int64   `json:"grid_x"`
	Y     int64   `json:"grid_y"`
	MinX  float64 `json:"min_x"`
	MinY  float64 `json:"min_y"`
	Count int     `json:"count"`
	Mean  float64 `json:"mean_error"`
	Max   float64 `json:"max_error"`
}

type Statistics struct {
	StableMatches      int     `json:"stable_matches"`
	TeleportMatches    int     `json:"teleport_matches"`
	Appeared           int     `json:"appeared"`
	Disappeared        int     `json:"disappeared"`
	MeanDistance       float64 `json:"mean_distance"`
	MedianDistance     float64 `json:"median_distance"`
	P95Distance        float64 `json:"p95_distance"`
	MaxDistance        float64 `json:"max_distance"`
	MeanReprojection   float64 `json:"mean_reprojection_error"`
	MedianReprojection float64 `json:"median_reprojection_error"`
	P95Reprojection    float64 `json:"p95_reprojection_error"`
	MaxReprojection    float64 `json:"max_reprojection_error"`
}
