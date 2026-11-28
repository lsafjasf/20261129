package vvc

import "fmt"

// ExtractOptions controls subpicture extraction.
type ExtractOptions struct {
	SubpicID   uint32
	Standalone bool // rewrite SPS/PPS/slice headers into a cropped stream
}

// Extract pulls one subpicture out of the stream.
//
// Raw mode (Standalone=false) emits a sub-bitstream: original parameter
// sets plus only the slices of the requested subpicture. It is suitable
// for inspection but is not a conformant standalone stream.
//
// Standalone mode additionally rewrites the SPS (picture cropped to the
// subpicture, subpicture signalling removed), the PPS (no partition) and
// every slice header (subpic id and entry points dropped), producing a
// stream shaped for independent decoding. This requires the subpicture to
// be motion- and loop-filter-constrained (verified up front) and the
// stream to stay within the parsed syntax profile.
func Extract(st *Stream, rep *Report, opt ExtractOptions) ([]byte, error) {
	sp := st.SPS.SubpicByID(opt.SubpicID)
	if sp == nil {
		return nil, fmt.Errorf("subpicture id %d not found in SPS", opt.SubpicID)
	}
	for _, v := range rep.Subpics {
		if v.Sp.ID == opt.SubpicID && !v.Extractable {
			return nil, fmt.Errorf("subpicture id %d is not independently extractable: %v",
				opt.SubpicID, v.Reasons)
		}
	}
	// Select output AUs: members of an outputtable group, minus the AUs
	// that must be dropped (RASL, broken references). GDR refresh-region
	// AUs are kept: they are required for decoding up to the recovery
	// point even though they must not be output.
	keep := map[int]bool{}
	for _, g := range rep.Groups {
		if !g.OutputOK {
			continue
		}
		drop := map[int]bool{}
		for _, di := range g.Drop {
			drop[di] = true
		}
		for i := g.StartAU; i <= g.EndAU; i++ {
			if !drop[i] {
				keep[i] = true
			}
		}
	}
	if len(keep) == 0 {
		return nil, fmt.Errorf("no access unit can start an independent output")
	}

	// In standalone mode, prepare the rewritten parameter sets up front.
	outSPS := st.SPS
	var newPPS map[uint32]*PPS
	if opt.Standalone {
		ctu := st.SPS.CtbSize()
		ns := *st.SPS
		ns.PicWidth = sp.CtuW * ctu
		ns.PicHeight = sp.CtuH * ctu
		ns.SubpicInfoPresent = false
		ns.Subpics = nil
		outSPS = &ns
		newPPS = map[uint32]*PPS{}
		for id, pps := range st.PPS {
			np := *pps
			np.PicWidth = ns.PicWidth
			np.PicHeight = ns.PicHeight
			np.NoPicPartition = true
			np.SubpicIDMappingPresent = false
			np.TileCols, np.TileRows = nil, nil
			newPPS[id] = &np
		}
	}

	var out []byte
	emit := func(nalType uint32, temporalIDPlus1 uint32, rbsp []byte) {
		out = append(out, MarshalNAL(nalType, temporalIDPlus1, rbsp)...)
	}
	emitRaw := func(n *NAL) {
		out = append(out, 0x00, 0x00, 0x00, 0x01)
		out = append(out, n.Raw...)
	}
	emitParam := func(n *NAL) error {
		if !opt.Standalone {
			emitRaw(n)
			return nil
		}
		switch n.Type {
		case NalSPS:
			rbsp, err := WriteSPS(outSPS)
			if err != nil {
				return err
			}
			emit(NalSPS, n.TemporalID+1, rbsp)
		case NalPPS:
			old, err := ParsePPS(n.RBSP, st.SPS)
			if err != nil {
				return err
			}
			rbsp, err := WritePPS(newPPS[old.ID], outSPS)
			if err != nil {
				return err
			}
			emit(NalPPS, n.TemporalID+1, rbsp)
		default:
			emitRaw(n)
		}
		return nil
	}

	for _, n := range st.Header {
		if err := emitParam(n); err != nil {
			return nil, err
		}
	}
	for _, au := range st.AUs {
		if !keep[au.Index] {
			continue
		}
		sliceIdx := 0
		for _, n := range au.NALs {
			switch {
			case IsVCL(n.Type):
				sh := au.Slices[sliceIdx]
				sliceIdx++
				if !sh.HasSubpicID || sh.SubpicID != opt.SubpicID {
					continue
				}
				if !opt.Standalone {
					emitRaw(n)
					continue
				}
				nsh := &SliceHeader{
					SliceType:           sh.SliceType,
					NoOutputOfPriorPics: sh.NoOutputOfPriorPics,
				}
				payloadOff := (sh.HeaderBits + 7) / 8
				var payload []byte
				if payloadOff < len(n.RBSP) {
					payload = n.RBSP[payloadOff:]
				}
				emit(n.Type, n.TemporalID+1, WriteSliceHeaderRBSP(nsh, n.Type, outSPS, payload))
			case n.Type == NalSPS || n.Type == NalPPS:
				if err := emitParam(n); err != nil {
					return nil, err
				}
			default:
				emitRaw(n)
			}
		}
	}
	return out, nil
}
