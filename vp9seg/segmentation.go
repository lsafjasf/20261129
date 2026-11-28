package vp9seg

// Segment feature levels, as defined by the VP9 specification.
const (
	SegLvlAltQ     = 0 // alternate quantizer
	SegLvlAltLF    = 1 // alternate loop filter strength
	SegLvlRefFrame = 2 // reference frame restriction
	SegLvlSkip     = 3 // skip (all coefficients zero)
	SegLvlMax      = 4
)

// MaxSegments is the number of segments in a VP9 segmentation map.
const MaxSegments = 8

// MaxQIndex is the largest valid VP9 quantizer index.
const MaxQIndex = 255

// Per-feature bit widths and signedness (VP9 spec 6.2.11).
var segFeatureBits = [SegLvlMax]int{8, 6, 2, 0}
var segFeatureSigned = [SegLvlMax]bool{true, true, false, false}
var segFeatureMax = [SegLvlMax]int{MaxQIndex, 63, 3, 0}

// Segmentation carries the segmentation state of a VP9 sequence. Feature
// data persists across frames until replaced by a frame with
// segmentation_update_data set, or reset by a keyframe, an intra-only frame
// or an error-resilient frame (setup_past_independence in the spec).
type Segmentation struct {
	Enabled        bool
	UpdateMap      bool
	TemporalUpdate bool
	UpdateData     bool
	AbsDelta       bool // true: absolute QP values; false: deltas from base_q_idx

	// TreeProbs and PredProbs code the segment IDs in the tile data.
	// They persist across frames as part of the entropy context.
	TreeProbs [7]uint8
	PredProbs [3]uint8

	FeatureEnabled [MaxSegments][SegLvlMax]bool
	FeatureData    [MaxSegments][SegLvlMax]int
}

// NewSegmentation returns the default (past-independent) state.
func NewSegmentation() *Segmentation {
	s := &Segmentation{}
	s.resetFeatures()
	s.TreeProbs = [7]uint8{255, 255, 255, 255, 255, 255, 255}
	s.PredProbs = [3]uint8{255, 255, 255}
	return s
}

// resetFeatures clears all segment features (vp9_clearall_segfeatures).
func (s *Segmentation) resetFeatures() {
	s.FeatureEnabled = [MaxSegments][SegLvlMax]bool{}
	s.FeatureData = [MaxSegments][SegLvlMax]int{}
	s.AbsDelta = false
}

// ResetPastIndependence restores the default state. It must be called when
// decoding a keyframe, an intra-only frame or an error-resilient frame.
func (s *Segmentation) ResetPastIndependence() {
	s.resetFeatures()
}

// QIndex returns the effective quantizer index for a block belonging to
// segment segID, given the frame-level base_q_idx. When the segment has an
// alternate quantizer feature, the result is either the absolute value or
// base_q_idx plus the signed delta, clamped to [0, 255].
func (s *Segmentation) QIndex(segID, baseQ int) int {
	if !s.Enabled || segID < 0 || segID >= MaxSegments {
		return baseQ
	}
	if !s.FeatureEnabled[segID][SegLvlAltQ] {
		return baseQ
	}
	q := s.FeatureData[segID][SegLvlAltQ]
	if !s.AbsDelta {
		q += baseQ
	}
	return clamp(q, 0, MaxQIndex)
}

// Lossless reports whether blocks of segment segID are coded losslessly:
// quantizer index 0 together with zero DC/AC delta-Q values.
func (s *Segmentation) Lossless(segID, baseQ, deltaQYDC, deltaQUVDC, deltaQUVAC int) bool {
	return s.QIndex(segID, baseQ) == 0 && deltaQYDC == 0 && deltaQUVDC == 0 && deltaQUVAC == 0
}

// Feature returns the (clamped) feature value for a segment, and whether
// the feature is enabled.
func (s *Segmentation) Feature(segID, level int) (int, bool) {
	return s.FeatureData[segID][level], s.FeatureEnabled[segID][level]
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// parseParams reads the segmentation params (VP9 spec 6.2.11) from the
// uncompressed header, updating the persistent state in place. Feature data
// is only cleared when segmentation_update_data is set (or via
// ResetPastIndependence); otherwise it carries over from previous frames.
func (s *Segmentation) parseParams(r *bitReader) error {
	s.UpdateMap = false
	s.UpdateData = false
	s.TemporalUpdate = false
	enabled, err := r.Bit()
	if err != nil {
		return err
	}
	s.Enabled = enabled != 0
	if !s.Enabled {
		return nil
	}
	um, err := r.Bit()
	if err != nil {
		return err
	}
	s.UpdateMap = um != 0
	if s.UpdateMap {
		for i := 0; i < 7; i++ {
			p, err := readProb(r, s.TreeProbs[i])
			if err != nil {
				return err
			}
			s.TreeProbs[i] = p
		}
		tu, err := r.Bit()
		if err != nil {
			return err
		}
		s.TemporalUpdate = tu != 0
		for i := 0; i < 3; i++ {
			if !s.TemporalUpdate {
				s.PredProbs[i] = 255
				continue
			}
			p, err := readProb(r, s.PredProbs[i])
			if err != nil {
				return err
			}
			s.PredProbs[i] = p
		}
	}
	ud, err := r.Bit()
	if err != nil {
		return err
	}
	s.UpdateData = ud != 0
	if !s.UpdateData {
		return nil
	}
	abs, err := r.Bit()
	if err != nil {
		return err
	}
	s.AbsDelta = abs != 0
	s.resetFeaturesKeepAbs()
	for seg := 0; seg < MaxSegments; seg++ {
		for lvl := 0; lvl < SegLvlMax; lvl++ {
			fe, err := r.Bit()
			if err != nil {
				return err
			}
			if fe == 0 {
				continue
			}
			s.FeatureEnabled[seg][lvl] = true
			bits := segFeatureBits[lvl]
			if bits == 0 {
				continue
			}
			mag, err := r.Bits(bits)
			if err != nil {
				return err
			}
			val := int(mag)
			if val > segFeatureMax[lvl] {
				val = segFeatureMax[lvl]
			}
			if segFeatureSigned[lvl] {
				sign, err := r.Bit()
				if err != nil {
					return err
				}
				if sign != 0 {
					val = -val
				}
			}
			s.FeatureData[seg][lvl] = val
		}
	}
	return nil
}

// resetFeaturesKeepAbs clears all features like resetFeatures but preserves
// the abs/delta flag just read from the header.
func (s *Segmentation) resetFeaturesKeepAbs() {
	abs := s.AbsDelta
	s.resetFeatures()
	s.AbsDelta = abs
}

// readProb reads a probability update: a 1-bit flag, and when set an 8-bit
// probability. When the flag is clear the previous value prev is kept.
func readProb(r *bitReader, prev uint8) (uint8, error) {
	update, err := r.Bit()
	if err != nil {
		return 0, err
	}
	if update == 0 {
		return prev, nil
	}
	p, err := r.Bits(8)
	if err != nil {
		return 0, err
	}
	return uint8(p), nil
}
