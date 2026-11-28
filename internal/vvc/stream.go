package vvc

import "fmt"

// AU is one access unit: parameter/PH NALs plus its VCL NALs.
type AU struct {
	Index   int
	NALs    []*NAL
	PH      *PH
	Slices  []*SliceHeader // parallel to VCL NALs in NALs
	VCLType uint32         // nal_unit_type of first VCL
	HasVCL  bool
	POC     int32
}

// FirstVCL returns the first VCL NAL of the AU, or nil.
func (au *AU) FirstVCL() *NAL {
	for _, n := range au.NALs {
		if IsVCL(n.Type) {
			return n
		}
	}
	return nil
}

// Stream is a parsed bitstream: parameter sets plus access units.
type Stream struct {
	SPS    *SPS
	PPS    map[uint32]*PPS
	AUs    []*AU
	Header []*NAL // non-VCL NALs before the first AU (VPS/SPS/PPS/SEI...)
}

// PPSForPH resolves the PPS referenced by a picture header.
func (s *Stream) PPSForPH(ph *PH) *PPS {
	if ph == nil {
		return nil
	}
	return s.PPS[ph.PpsID]
}

// ParseStream splits and parses an Annex B VVC bitstream.
func ParseStream(data []byte) (*Stream, error) {
	nals, err := SplitAnnexB(data)
	if err != nil {
		return nil, err
	}
	st := &Stream{PPS: map[uint32]*PPS{}}
	var cur *AU
	flush := func() {
		if cur != nil && len(cur.NALs) > 0 {
			st.AUs = append(st.AUs, cur)
		}
		cur = nil
	}
	for _, n := range nals {
		switch n.Type {
		case NalSPS:
			sps, err := ParseSPS(n.RBSP)
			if err != nil {
				return nil, err
			}
			st.SPS = sps
		case NalPPS:
			if st.SPS == nil {
				return nil, fmt.Errorf("PPS before SPS at offset %d", n.Offset)
			}
			pps, err := ParsePPS(n.RBSP, st.SPS)
			if err != nil {
				return nil, err
			}
			st.PPS[pps.ID] = pps
		}
		// AU boundary: AUD, PH NAL, or EOS/EOB.
		if n.Type == NalAUD || n.Type == NalPH || n.Type == NalEOS || n.Type == NalEOB {
			flush()
		}
		if cur == nil {
			cur = &AU{Index: len(st.AUs)}
		}
		cur.NALs = append(cur.NALs, n)
		if IsVCL(n.Type) && !cur.HasVCL {
			cur.VCLType = n.Type
			cur.HasVCL = true
		}
	}
	flush()
	// Drop empty AUs and re-index; collect pre-first-AU header NALs.
	var aus []*AU
	for _, au := range st.AUs {
		if au.FirstVCL() == nil {
			st.Header = append(st.Header, au.NALs...)
			continue
		}
		au.Index = len(aus)
		aus = append(aus, au)
	}
	st.AUs = aus
	if st.SPS == nil {
		return nil, fmt.Errorf("no SPS found in stream")
	}
	if err := st.parsePictures(); err != nil {
		return nil, err
	}
	return st, nil
}

// parsePictures parses PH and slice headers per AU and derives POC values.
func (s *Stream) parsePictures() error {
	maxPOCLsb := int32(1) << s.SPS.Log2MaxPOCLsb
	var prevLsb, prevMsb int32
	for _, au := range s.AUs {
		for _, n := range au.NALs {
			switch {
			case n.Type == NalPH:
				ph, err := ParsePH(n.RBSP, s.SPS)
				if err != nil {
					return fmt.Errorf("AU %d: %w", au.Index, err)
				}
				au.PH = ph
			case IsVCL(n.Type):
				pps := s.PPSForPH(au.PH)
				sh, err := ParseSliceHeader(n.RBSP, n.Type, s.SPS, pps)
				if err != nil {
					return fmt.Errorf("AU %d: %w", au.Index, err)
				}
				au.Slices = append(au.Slices, sh)
			}
		}
		if au.PH == nil {
			return fmt.Errorf("AU %d: no picture header (PH NAL) found", au.Index)
		}
		// POC derivation (H.266 8.3.1, no long-term refs in this profile).
		lsb := int32(au.PH.POCLsb)
		var msb int32
		if au.PH.HasPOCMsbCycle {
			msb = int32(au.PH.POCMsbCycle) * maxPOCLsb
		} else if IsIRAP(au.VCLType) {
			msb = 0
		} else {
			switch {
			case lsb < prevLsb && prevLsb-lsb >= maxPOCLsb/2:
				msb = prevMsb + maxPOCLsb
			case lsb > prevLsb && lsb-prevLsb > maxPOCLsb/2:
				msb = prevMsb - maxPOCLsb
			default:
				msb = prevMsb
			}
		}
		au.POC = msb + lsb
		// prev* track the previous TRAIL/STSA picture with TemporalId 0.
		if (au.VCLType == NalTRAIL || au.VCLType == NalSTSA) && au.FirstVCL().TemporalID == 0 {
			prevLsb, prevMsb = lsb, msb
		}
	}
	return nil
}
