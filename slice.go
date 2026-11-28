package hevcau

import "fmt"

// SliceHeader is the small prefix of slice_segment_header() that determines
// access-unit-internal order and dependency relationships.
type SliceHeader struct {
	First          bool
	Dependent      bool
	Address        uint32
	PPSID          uint32
	PicSizeInCtbsY uint32
	Complete       bool
}

func parseSliceHeader(n *NALUnit, spsByID map[uint32]*SPS, ppsByID map[uint32]*PPS) (*SliceHeader, error) {
	if len(n.Raw) < 3 {
		return nil, fmt.Errorf("%w: slice NAL is too short", errBitstream)
	}
	r := newBitReader(rbspFromEBSP(n.Raw[2:]))

	first := r.flag()
	if n.IsIRAP() {
		r.u(1) // no_output_of_prior_pics_flag
	}
	ppsID := r.ue()
	if r.error() != nil {
		return &SliceHeader{First: first, PPSID: ppsID}, r.error()
	}

	header := &SliceHeader{First: first, PPSID: ppsID}
	pps := ppsByID[ppsID]
	if pps == nil {
		return header, fmt.Errorf("slice references PPS %d, which is not present before the slice", ppsID)
	}
	sps := spsByID[pps.SPSID]
	if sps == nil {
		return header, fmt.Errorf("PPS %d references SPS %d, which is not present before the slice", ppsID, pps.SPSID)
	}
	header.PicSizeInCtbsY = sps.PicSizeInCtbsY
	if first {
		header.Complete = true
		return header, r.error()
	}

	if pps.DependentSliceSegmentsEnabled {
		header.Dependent = r.flag()
	}
	addressBits := ceilLog2(int(sps.PicSizeInCtbsY))
	header.Address = uint32(r.u(addressBits))
	if r.error() != nil {
		return header, r.error()
	}
	header.Complete = true
	return header, nil
}
