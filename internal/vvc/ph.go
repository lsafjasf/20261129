package vvc

import "fmt"

// PH holds the picture_header_structure fields relevant to dependency analysis.
type PH struct {
	GdrOrIrap         bool
	NonRef            bool
	Gdr               bool
	InterSliceAllowed bool
	IntraSliceAllowed bool
	PpsID             uint32
	POCLsb            uint32
	RecoveryPOCcnt    uint32 // valid when Gdr
	POCMsbCycle       uint32
	HasPOCMsbCycle    bool
	RPLSpsFlag        [2]bool
	RPLIdx            [2]int // index into SPS RPL when RPLSpsFlag; -1 when explicit
	RPLExplicit       [2]*RefPicList
}

// ParsePH parses a PH NAL unit RBSP (picture_header_structure).
// Tool-parameter sections gated by SPS flags beyond the RPL section
// (ALF/LMCS/scaling-list/WP/SAO/deblocking info in PH) are assumed absent.
func ParsePH(rbsp []byte, sps *SPS) (*PH, error) {
	r := NewBitReader(rbsp)
	ph := &PH{RPLIdx: [2]int{-1, -1}}
	var err error
	u1 := func() bool { v, e := r.U(1); err = firstErr(err, e); return v == 1 }
	ue := func() uint32 { v, e := r.UE(); err = firstErr(err, e); return v }

	ph.GdrOrIrap = u1()
	ph.NonRef = u1()
	if ph.GdrOrIrap {
		ph.Gdr = u1()
	}
	ph.InterSliceAllowed = u1()
	if ph.InterSliceAllowed {
		ph.IntraSliceAllowed = u1()
	}
	ph.PpsID = ue()
	v, e := r.U(int(sps.Log2MaxPOCLsb))
	err = firstErr(err, e)
	ph.POCLsb = v
	if ph.Gdr {
		ph.RecoveryPOCcnt = ue()
	}
	for i := uint32(0); i < 8*sps.NumExtraPHBitsBytes; i++ {
		u1()
	}
	if sps.POCMsbCycleFlag {
		if u1() {
			ph.HasPOCMsbCycle = true
			v, e := r.U(int(sps.POCMsbCycleLen))
			err = firstErr(err, e)
			ph.POCMsbCycle = v
		}
	}
	if err != nil {
		return nil, fmt.Errorf("ph: %w", err)
	}
	if ph.InterSliceAllowed {
		numLists := 2
		if sps.RPL1SameAsRPL0 {
			numLists = 1
		}
		for i := 0; i < numLists; i++ {
			if sps.NumRefPicLists[i] > 0 {
				ph.RPLSpsFlag[i] = u1()
			}
			if ph.RPLSpsFlag[i] {
				ph.RPLIdx[i] = 0
				if sps.NumRefPicLists[i] > 1 {
					v, e := r.U(CeilLog2(sps.NumRefPicLists[i]))
					err = firstErr(err, e)
					ph.RPLIdx[i] = int(v)
				}
			} else {
				rpl, e := parseRefPicListStruct(r, sps)
				if e != nil {
					return nil, fmt.Errorf("ph: %w", e)
				}
				ph.RPLExplicit[i] = rpl
			}
		}
		if sps.RPL1SameAsRPL0 {
			ph.RPLSpsFlag[1] = ph.RPLSpsFlag[0]
			ph.RPLIdx[1] = ph.RPLIdx[0]
			ph.RPLExplicit[1] = ph.RPLExplicit[0]
		}
	}
	if err != nil {
		return nil, fmt.Errorf("ph: %w", err)
	}
	return ph, nil
}

// RefDeltas returns the effective short-term reference POC deltas for list i.
func (ph *PH) RefDeltas(sps *SPS, i int) []int32 {
	if !ph.InterSliceAllowed {
		return nil
	}
	if ph.RPLSpsFlag[i] {
		idx := ph.RPLIdx[i]
		if idx >= 0 && idx < len(sps.RefPicLists[i]) {
			return sps.RefPicLists[i][idx].DeltaPOCs
		}
		return nil
	}
	if ph.RPLExplicit[i] != nil {
		return ph.RPLExplicit[i].DeltaPOCs
	}
	return nil
}
