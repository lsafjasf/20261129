package hevcau

import "fmt"

// PPS contains the header switches needed before a slice_segment_header can be
// decoded, plus the SPS that defines the address field width.
type PPS struct {
	ID                            uint32
	SPSID                         uint32
	DependentSliceSegmentsEnabled bool
}

func parsePPS(raw []byte) (*PPS, error) {
	if len(raw) < 3 {
		return nil, fmt.Errorf("%w: PPS is too short", errBitstream)
	}
	r := newBitReader(rbspFromEBSP(raw[2:]))

	ppsID := r.ue()
	spsID := r.ue()
	dependentSliceSegmentsEnabled := r.flag()
	if r.error() != nil {
		return nil, r.error()
	}

	return &PPS{
		ID:                            ppsID,
		SPSID:                         spsID,
		DependentSliceSegmentsEnabled: dependentSliceSegmentsEnabled,
	}, nil
}
