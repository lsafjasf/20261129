package vvc

import (
	"fmt"
	"strings"
)

// SubpicVerdict states whether one subpicture can be extracted as an
// independently decodable region.
type SubpicVerdict struct {
	Sp          SubpicInfo
	Extractable bool
	Reasons     []string
}

// AUGroup is a run of access units considered for independent output.
type AUGroup struct {
	StartAU     int
	EndAU       int
	StartPOC    int32
	EndPOC      int32
	Kind        string // IDR / CRA / GDR
	RecoveryPOC int32  // GDR only: first POC that may be output
	OutputOK    bool
	Blocked     []int // AU indices that cannot be output (displayed)
	Drop        []int // AU indices to remove on extraction (RASL, broken refs)
	Notes       []string
}

// Report is the full analysis result.
type Report struct {
	Stream     *Stream
	Subpics    []SubpicVerdict
	Groups     []AUGroup
	BlockedAUs map[int][]string // AU index -> reasons it cannot be output independently
}

// Analyze performs subpicture and reference-dependency analysis.
func Analyze(st *Stream) *Report {
	rep := &Report{Stream: st, BlockedAUs: map[int][]string{}}
	sps := st.SPS

	// 1. Spatial extractability per subpicture.
	for _, sp := range sps.Subpics {
		v := SubpicVerdict{Sp: sp, Extractable: true}
		if !sp.TreatedAsPic {
			v.Extractable = false
			v.Reasons = append(v.Reasons,
				"sps_subpic_treated_as_pic_flag=0: inter prediction may cross the subpicture boundary")
		}
		if sp.LoopFilterAcross {
			v.Extractable = false
			v.Reasons = append(v.Reasons,
				"sps_loop_filter_across_subpic_enabled_flag=1: deblocking/SAO/ALF cross the boundary, no bit-exact extraction")
		}
		if len(v.Reasons) == 0 {
			v.Reasons = append(v.Reasons, "motion-constrained and loop-filter-constrained: clean sub-bitstream extraction possible")
		}
		rep.Subpics = append(rep.Subpics, v)
	}

	// 2. Temporal dependency: walk AUs, find anchors (IDR/CRA/GDR).
	var cur *AUGroup
	finish := func() {
		if cur != nil {
			rep.Groups = append(rep.Groups, *cur)
			cur = nil
		}
	}
	for _, au := range st.AUs {
		// Reference check: POCs referenced by this picture.
		var refPOCs []int32
		if au.PH != nil {
			for l := 0; l < 2; l++ {
				for _, d := range au.PH.RefDeltas(sps, l) {
					refPOCs = append(refPOCs, au.POC+d)
				}
			}
		}
		isAnchor := false
		kind := ""
		switch {
		case au.VCLType == NalIDRWRADL || au.VCLType == NalIDRNLP:
			isAnchor, kind = true, "IDR"
		case au.VCLType == NalCRA:
			isAnchor, kind = true, "CRA"
		case au.PH != nil && au.PH.Gdr:
			isAnchor, kind = true, "GDR"
		}
		if isAnchor {
			finish()
			cur = &AUGroup{StartAU: au.Index, StartPOC: au.POC, Kind: kind, OutputOK: true}
			if kind == "GDR" {
				cur.RecoveryPOC = au.POC + int32(au.PH.RecoveryPOCcnt)
				cur.Notes = append(cur.Notes, fmt.Sprintf(
					"GDR picture, recovery_poc_cnt=%d: decode from AU %d, output only from POC %d",
					au.PH.RecoveryPOCcnt, au.Index, cur.RecoveryPOC))
			}
		}
		if cur == nil {
			// Picture before the first anchor: cannot start an output here.
			rep.BlockedAUs[au.Index] = append(rep.BlockedAUs[au.Index],
				"before the first IRAP/GDR recovery point: no decodable anchor")
			continue
		}
		cur.EndAU = au.Index
		cur.EndPOC = au.POC

		// RASL pictures of a CRA cannot be decoded without the previous CVS.
		if au.VCLType == NalRASL {
			cur.Blocked = append(cur.Blocked, au.Index)
			cur.Drop = append(cur.Drop, au.Index)
			rep.BlockedAUs[au.Index] = append(rep.BlockedAUs[au.Index],
				"RASL leading picture of a CRA: may reference pictures of the previous CVS, must be discarded on random access")
		}
		// GDR refresh region: pictures before the recovery point must be
		// decoded but cannot be output (only partially refreshed).
		if cur.Kind == "GDR" && au.POC < cur.RecoveryPOC {
			cur.Blocked = append(cur.Blocked, au.Index)
			rep.BlockedAUs[au.Index] = append(rep.BlockedAUs[au.Index],
				fmt.Sprintf("inside GDR refresh region (recovery at POC %d): decode-only, not outputtable", cur.RecoveryPOC))
		}
		// References pointing before the group start break independence.
		// For GDR groups this only applies at/after the recovery point:
		// earlier pictures of the group are expected to reference the
		// previous CVS (that is how gradual refresh works).
		for _, rp := range refPOCs {
			if rp >= cur.StartPOC {
				continue
			}
			if cur.Kind != "GDR" || au.POC >= cur.RecoveryPOC {
				cur.Blocked = append(cur.Blocked, au.Index)
				cur.Drop = append(cur.Drop, au.Index)
				rep.BlockedAUs[au.Index] = append(rep.BlockedAUs[au.Index],
					fmt.Sprintf("references POC %d which lies before the group start POC %d", rp, cur.StartPOC))
			}
			break
		}
	}
	finish()
	return rep
}

// Text renders the analysis report.
func (r *Report) Text() string {
	var b strings.Builder
	sps := r.Stream.SPS
	fmt.Fprintf(&b, "Picture: %dx%d luma, CTU %d, %dx%d CTBs\n",
		sps.PicWidth, sps.PicHeight, sps.CtbSize(), sps.PicWidthInCtbs(), sps.PicHeightInCtbs())
	if !sps.SubpicInfoPresent {
		b.WriteString("sps_subpic_info_present_flag=0: no subpictures in stream\n")
	} else {
		fmt.Fprintf(&b, "Subpictures: %d (independent_subpics=%v, same_size=%v, id_len=%d, mapping_in_sps=%v)\n",
			len(sps.Subpics), sps.IndependentSubpics, sps.SubpicSameSize, sps.SubpicIDLen, sps.SubpicIDMapping)
	}
	for _, v := range r.Subpics {
		sp := v.Sp
		status := "EXTRACTABLE"
		if !v.Extractable {
			status = "NOT independently extractable"
		}
		fmt.Fprintf(&b, "  subpic id=%-3d idx=%d pos=(%d,%d) size=%dx%d CTB (%dx%d luma) treated_as_pic=%v loop_filter_across=%v -> %s\n",
			sp.ID, sp.Index, sp.CtuX, sp.CtuY, sp.CtuW, sp.CtuH,
			sp.CtuW*sps.CtbSize(), sp.CtuH*sps.CtbSize(),
			sp.TreatedAsPic, sp.LoopFilterAcross, status)
		for _, reason := range v.Reasons {
			fmt.Fprintf(&b, "      - %s\n", reason)
		}
	}
	b.WriteString("\nAccess units:\n")
	for _, au := range r.Stream.AUs {
		var slices []string
		for _, sh := range au.Slices {
			slices = append(slices, fmt.Sprintf("subpic=%d/%s/ep=%d", sh.SubpicID, SliceTypeName(sh.SliceType), sh.NumEntryPoints))
		}
		var refs []string
		if au.PH != nil {
			for l := 0; l < 2; l++ {
				for _, d := range au.PH.RefDeltas(sps, l) {
					refs = append(refs, fmt.Sprintf("L%d->POC%d", l, au.POC+d))
				}
			}
		}
		fmt.Fprintf(&b, "  AU %-2d POC %-3d %-11s slices=[%s] refs=[%s]",
			au.Index, au.POC, NalTypeName(au.VCLType),
			strings.Join(slices, " "), strings.Join(refs, " "))
		if reasons, ok := r.BlockedAUs[au.Index]; ok {
			fmt.Fprintf(&b, "  BLOCKED: %s", strings.Join(reasons, "; "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\nOutput groups (independently decodable units):\n")
	for _, g := range r.Groups {
		ok := "OK"
		if !g.OutputOK {
			ok = "NOT outputtable"
		}
		fmt.Fprintf(&b, "  group AU %d..%d (POC %d..%d), anchor=%s -> %s\n",
			g.StartAU, g.EndAU, g.StartPOC, g.EndPOC, g.Kind, ok)
		for _, n := range g.Notes {
			fmt.Fprintf(&b, "      note: %s\n", n)
		}
		for _, auIdx := range g.Blocked {
			fmt.Fprintf(&b, "      cannot be output independently: AU %d (POC %d): %s\n",
				auIdx, r.Stream.AUs[auIdx].POC, strings.Join(r.BlockedAUs[auIdx], "; "))
		}
	}
	return b.String()
}
