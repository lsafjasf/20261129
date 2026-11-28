package vvc

import "fmt"

// Slice types (sh_slice_type).
const (
	SliceB = 0
	SliceP = 1
	SliceI = 2
)

func SliceTypeName(t uint32) string {
	switch t {
	case SliceB:
		return "B"
	case SliceP:
		return "P"
	case SliceI:
		return "I"
	}
	return "?"
}

// SliceHeader holds the parsed slice header fields.
type SliceHeader struct {
	SubpicID            uint32
	HasSubpicID         bool
	SliceType           uint32
	NoOutputOfPriorPics bool
	NumEntryPoints      uint32 // sh_num_entry_points_minus1 + 1 (0 when none)
	EntryPointOffsets   []uint32
	HeaderBits          int // bit length of the parsed header within the RBSP
}

// ParseSliceHeader parses the slice header of a VCL NAL unit.
// Assumes the picture header is carried in a separate PH NAL unit
// (sh_picture_header_in_slice_header_flag = 0) and that tool-parameter
// sections gated by SPS/PPS flags beyond the parsed profile are absent.
func ParseSliceHeader(rbsp []byte, nalType uint32, sps *SPS, pps *PPS) (*SliceHeader, error) {
	r := NewBitReader(rbsp)
	sh := &SliceHeader{}
	var err error
	u1 := func() bool { v, e := r.U(1); err = firstErr(err, e); return v == 1 }
	ue := func() uint32 { v, e := r.UE(); err = firstErr(err, e); return v }

	if u1() { // sh_picture_header_in_slice_header_flag
		return nil, fmt.Errorf("slice: picture header in slice header not supported")
	}
	if sps.SubpicInfoPresent {
		v, e := r.U(int(sps.SubpicIDLen))
		err = firstErr(err, e)
		sh.SubpicID = v
		sh.HasSubpicID = true
	}
	// sh_slice_address: with rect slices and one slice per subpicture,
	// NumSlicesInSubpic == 1 and tiles do not require addressing here.
	for i := uint32(0); i < 8*sps.NumExtraSHBitsBytes; i++ {
		u1()
	}
	sh.SliceType = ue()
	if nalType == NalIDRWRADL || nalType == NalIDRNLP || nalType == NalCRA {
		sh.NoOutputOfPriorPics = u1()
	}
	if sh.SliceType != SliceI {
		if u1() { // num_ref_idx_active_override_flag
			ue() // sh_num_ref_idx_active_minus1[0]
			if sh.SliceType == SliceB {
				ue() // sh_num_ref_idx_active_minus1[1]
			}
		}
	}
	if _, e := r.SE(); e != nil { // sh_slice_qp_delta
		return nil, fmt.Errorf("slice: %w", e)
	}
	if err != nil {
		return nil, fmt.Errorf("slice: %w", err)
	}
	numEntryPoints := deriveNumEntryPoints(sps, pps, sh)
	if sps.EntryPointOffsets && numEntryPoints > 0 {
		n := ue()
		if n > 0 {
			offsetLen := ue() + 1
			if offsetLen > 32 {
				return nil, fmt.Errorf("slice: sh_offset_len_minus1+1 = %d too large", offsetLen)
			}
			for i := uint32(0); i < n; i++ {
				v, e := r.U(int(offsetLen))
				err = firstErr(err, e)
				sh.EntryPointOffsets = append(sh.EntryPointOffsets, v+1)
			}
		}
		sh.NumEntryPoints = n
	}
	if err != nil {
		return nil, fmt.Errorf("slice: %w", err)
	}
	sh.HeaderBits = r.Pos()
	return sh, nil
}

// deriveNumEntryPoints computes the number of tile/WPP entry points of the
// slice: tiles in slice beyond the first, plus (with WPP) CTU rows in slice
// beyond the first row of each tile.
func deriveNumEntryPoints(sps *SPS, pps *PPS, sh *SliceHeader) uint32 {
	if pps == nil || !pps.RectSlice || !pps.SingleSlicePerSubpic {
		return 0
	}
	sp := sps.SubpicByID(sh.SubpicID)
	if sp == nil {
		return 0
	}
	tiles := pps.TilesInSubpic(sp)
	n := uint32(0)
	if tiles > 1 {
		n += uint32(tiles - 1)
	}
	if sps.EntropyCodingSync && sp.CtuH > 1 {
		// WPP: one entry point per additional CTU row of the slice.
		n += sp.CtuH - 1
	}
	return n
}
