package vvc

import "fmt"

// WriteSPS re-serializes an SPS within the parsed syntax profile.
// Fields outside the profile (PTL, conformance window, resolution change,
// long-term refs, extra header bits) must be unset.
func WriteSPS(s *SPS) ([]byte, error) {
	if s.PTLPresent {
		return nil, fmt.Errorf("write sps: profile_tier_level not supported")
	}
	if s.ConfWindow || s.ResChangeInCLVS {
		return nil, fmt.Errorf("write sps: conformance/res-change windows not supported")
	}
	if s.NumExtraSHBitsBytes > 0 || s.NumExtraPHBitsBytes > 0 {
		return nil, fmt.Errorf("write sps: extra header bits not supported")
	}
	if s.LongTermRefPics {
		return nil, fmt.Errorf("write sps: long-term reference pictures not supported")
	}
	w := &BitWriter{}
	w.U(s.ID, 4)
	w.U(s.VPSID, 4)
	w.U(s.MaxSublayersMinus1, 3)
	w.U(s.ChromaFormatIDC, 2)
	w.U(s.Log2CtuSizeMinus5, 2)
	w.U1(0) // sps_ptl_dpb_hrd_params_present_flag
	boolBit(w, s.GDREnabled)
	boolBit(w, s.RefPicResampling)
	w.UE(s.PicWidth)
	w.UE(s.PicHeight)
	w.U1(0) // sps_conformance_window_flag
	boolBit(w, s.SubpicInfoPresent)
	if s.SubpicInfoPresent {
		if err := writeSubpicInfo(w, s); err != nil {
			return nil, err
		}
	}
	w.UE(s.BitDepthMinus8)
	boolBit(w, s.EntropyCodingSync)
	boolBit(w, s.EntryPointOffsets)
	w.U(s.Log2MaxPOCLsb-4, 4)
	boolBit(w, s.POCMsbCycleFlag)
	if s.POCMsbCycleFlag {
		w.UE(s.POCMsbCycleLen - 1)
	}
	w.U(0, 2) // sps_num_extra_sh_bits_bytes
	w.U(0, 2) // sps_num_extra_ph_bits_bytes
	w.U1(0)   // sps_sublayer_dpb_params_flag
	w.U1(0)   // sps_long_term_ref_pics_flag
	w.U1(0)   // sps_inter_layer_prediction_enabled_flag
	boolBit(w, s.IDRRefPicList)
	boolBit(w, s.RPL1SameAsRPL0)
	numLists := 2
	if s.RPL1SameAsRPL0 {
		numLists = 1
	}
	for i := 0; i < numLists; i++ {
		w.UE(s.NumRefPicLists[i])
		for j := uint32(0); j < s.NumRefPicLists[i]; j++ {
			writeRefPicListStruct(w, &s.RefPicLists[i][j])
		}
	}
	w.WriteRBSPTrailing()
	return w.Bytes(), nil
}

func writeSubpicInfo(w *BitWriter, s *SPS) error {
	n := uint32(len(s.Subpics))
	w.UE(n - 1)
	boolBit(w, s.IndependentSubpics)
	boolBit(w, s.SubpicSameSize)
	xBits := CeilLog2(s.PicWidthInCtbs())
	yBits := CeilLog2(s.PicHeightInCtbs())
	for i, sp := range s.Subpics {
		if i > 0 && s.PicWidth > s.CtbSize() {
			w.U(sp.CtuX, xBits)
		}
		if i > 0 && s.PicHeight > s.CtbSize() {
			w.U(sp.CtuY, yBits)
		}
		if i < len(s.Subpics)-1 && s.PicWidth > s.CtbSize() {
			w.U(sp.CtuW-1, xBits)
		}
		if i < len(s.Subpics)-1 && s.PicHeight > s.CtbSize() {
			w.U(sp.CtuH-1, yBits)
		}
		if !s.IndependentSubpics {
			boolBit(w, sp.TreatedAsPic)
			boolBit(w, sp.LoopFilterAcross)
		}
	}
	w.UE(s.SubpicIDLen - 1)
	if s.SubpicIDMapping {
		w.U1(1) // explicitly_signalled
		w.U1(1) // mapping_present
		for _, sp := range s.Subpics {
			w.U(sp.ID, int(s.SubpicIDLen))
		}
	} else {
		w.U1(0)
	}
	return nil
}

func writeRefPicListStruct(w *BitWriter, rpl *RefPicList) {
	w.UE(uint32(len(rpl.DeltaPOCs)))
	for _, d := range rpl.DeltaPOCs {
		abs := d
		if abs < 0 {
			abs = -abs
		}
		w.UE(uint32(abs))
		if abs > 0 {
			if d < 0 {
				w.U1(1)
			} else {
				w.U1(0)
			}
		}
	}
}

// WritePPS re-serializes a PPS within the parsed syntax profile.
func WritePPS(p *PPS, sps *SPS) ([]byte, error) {
	if p.ConfWindow || p.ScalingWindow {
		return nil, fmt.Errorf("write pps: conformance/scaling windows not supported")
	}
	w := &BitWriter{}
	w.UE(p.ID)
	w.UE(p.SpsID)
	boolBit(w, p.MixedNaluTypes)
	w.UE(p.PicWidth)
	w.UE(p.PicHeight)
	w.U1(0) // pps_conformance_window_flag
	w.U1(0) // pps_scaling_window_explicit_signalling_flag
	boolBit(w, p.OutputFlag)
	boolBit(w, p.NoPicPartition)
	boolBit(w, p.SubpicIDMappingPresent)
	if p.SubpicIDMappingPresent {
		numSubpics := uint32(len(p.SubpicIDs))
		idLen := sps.SubpicIDLen
		if !p.NoPicPartition {
			w.UE(numSubpics - 1)
			w.UE(idLen - 1)
		}
		for _, id := range p.SubpicIDs {
			w.U(id, int(idLen))
		}
	}
	if p.NoPicPartition {
		w.WriteRBSPTrailing()
		return w.Bytes(), nil
	}
	w.U(p.Log2CtuSizeMinus5, 2)
	w.UE(uint32(len(p.TileCols) - 1))
	w.UE(uint32(len(p.TileRows) - 1))
	for _, cw := range p.TileCols {
		w.UE(cw - 1)
	}
	for _, rh := range p.TileRows {
		w.UE(rh - 1)
	}
	if p.NumTiles() > 1 {
		boolBit(w, p.LoopFilterAcrossTiles)
	}
	boolBit(w, p.RectSlice)
	if !p.RectSlice {
		return nil, fmt.Errorf("write pps: non-rectangular slices not supported")
	}
	boolBit(w, p.SingleSlicePerSubpic)
	if !p.SingleSlicePerSubpic {
		return nil, fmt.Errorf("write pps: multiple slices per subpicture not supported")
	}
	numSlices := uint32(1)
	if sps != nil && sps.SubpicInfoPresent {
		numSlices = uint32(len(sps.Subpics))
	}
	if numSlices > 1 {
		boolBit(w, p.LoopFilterAcrossSlices)
	}
	w.WriteRBSPTrailing()
	return w.Bytes(), nil
}

// WriteSliceHeaderRBSP re-serializes a slice header within the parsed
// profile and appends the given payload bytes after byte alignment.
func WriteSliceHeaderRBSP(sh *SliceHeader, nalType uint32, sps *SPS, payload []byte) []byte {
	w := &BitWriter{}
	w.U1(0) // sh_picture_header_in_slice_header_flag
	if sps.SubpicInfoPresent {
		w.U(sh.SubpicID, int(sps.SubpicIDLen))
	}
	w.UE(sh.SliceType)
	if nalType == NalIDRWRADL || nalType == NalIDRNLP || nalType == NalCRA {
		boolBit(w, sh.NoOutputOfPriorPics)
	}
	if sh.SliceType != SliceI {
		w.U1(0) // num_ref_idx_active_override_flag
	}
	w.SE(0) // sh_slice_qp_delta
	if sps.EntryPointOffsets && sh.NumEntryPoints > 0 {
		w.UE(sh.NumEntryPoints - 1)
		var maxOff uint32
		for _, off := range sh.EntryPointOffsets {
			if off > 0 && off-1 > maxOff {
				maxOff = off - 1
			}
		}
		offsetLen := 1
		for offsetLen < 4 && (uint32(1)<<(8*offsetLen))-1 < maxOff {
			offsetLen++
		}
		w.UE(uint32(offsetLen - 1))
		for _, off := range sh.EntryPointOffsets {
			w.U(off-1, 8*offsetLen)
		}
	}
	w.WriteRBSPTrailing()
	out := w.Bytes()
	return append(out, payload...)
}

func boolBit(w *BitWriter, b bool) {
	if b {
		w.U1(1)
	} else {
		w.U1(0)
	}
}
