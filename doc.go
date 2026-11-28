// Package volcal recovers a small camera array's relative calibration from
// marker observations when the original extrinsic file is unavailable.
//
// Markers may carry known 3D positions, in which case each camera is solved
// against that marker map, or may be known only by ID across views, in which
// case the package performs a normalized multi-view reconstruction. Metric
// scale is never inferred from pixels alone; it requires a measured marker
// distance or an explicit unit conversion.
//
// Solve returns every input camera. Cameras with insufficient evidence,
// mirrored readings, polarity conflicts, planar sign ambiguity, or repeated
// marker symmetry are marked manual_review and placed in ManualQueue together
// with all competing pose candidates.
package volcal
