package vvc

import (
	"fmt"
	"sort"
	"strings"
)

type psInstance struct {
	ParamSet
	spsID  uint8
	sps    *spsInfo
	pps    *ppsInfo
	active map[int]bool
}

type ppsCacheKey struct {
	pps int
	sps int
}

type ppsCacheEntry struct {
	info *ppsInfo
	err  error
}

type phContext struct {
	ph  *pictureHeaderInfo
	sps *spsInfo
	pps *ppsInfo
}

type analyzer struct {
	nals       []NALUnit
	instances  []*psInstance
	byKey      map[ParamKey][]*psInstance
	ppsCache   map[ppsCacheKey]ppsCacheEntry
	activeByAU map[int]map[int]bool
	phByAU     map[int]map[uint8]*phContext
	auInfo     []AUInfo
	refs       []Reference
	violations []Violation
}

func analyzeTimeline(nals []NALUnit) (*Report, error) {
	if len(nals) == 0 {
		return nil, fmt.Errorf("no NAL units")
	}
	maxAU := 0
	for i := range nals {
		if nals[i].AUIndex > maxAU {
			maxAU = nals[i].AUIndex
		}
	}
	a := &analyzer{
		nals:       nals,
		byKey:      make(map[ParamKey][]*psInstance),
		ppsCache:   make(map[ppsCacheKey]ppsCacheEntry),
		activeByAU: make(map[int]map[int]bool),
		phByAU:     make(map[int]map[uint8]*phContext),
		auInfo:     make([]AUInfo, maxAU+1),
	}
	for i := range a.auInfo {
		a.auInfo[i].Index = i
		a.auInfo[i].Offset = -1
	}
	for i := range nals {
		au := nals[i].AUIndex
		if a.auInfo[au].Offset < 0 || nals[i].Offset < a.auInfo[au].Offset {
			a.auInfo[au].Offset = nals[i].Offset
		}
	}
	a.collectDefinitions()
	a.walkUses()
	report := a.buildReport()
	return report, nil
}

func (a *analyzer) collectDefinitions() {
	for i := range a.nals {
		n := &a.nals[i]
		switch n.Header.Type {
		case NalSPS:
			sps, err := parseSPS(n.RBSP)
			inst := &psInstance{
				ParamSet: ParamSet{
					Key:      ParamKey{Kind: KindSPS, Layer: n.Header.LayerID},
					NALIndex: n.Index,
					AU:       n.AUIndex,
					Offset:   n.Offset,
					NALType:  n.Header.Type,
				},
			}
			if err != nil {
				inst.ParseErr = err.Error()
				inst.Key.ID = parseSPSIDBestEffort(n.RBSP)
			} else {
				inst.Key.ID = sps.id
				inst.sps = sps
			}
			a.addInstance(inst)
		case NalPPS:
			id, spsID, err := parsePPSIDs(n.RBSP)
			inst := &psInstance{
				ParamSet: ParamSet{
					Key:      ParamKey{Kind: KindPPS, Layer: n.Header.LayerID, ID: id},
					NALIndex: n.Index,
					AU:       n.AUIndex,
					Offset:   n.Offset,
					NALType:  n.Header.Type,
				},
				spsID: spsID,
			}
			if err != nil {
				inst.ParseErr = err.Error()
			}
			a.addInstance(inst)
		case NALPrefixAPS, NALSuffixAPS:
			typ, id, err := parseAPSIDs(n.RBSP)
			inst := &psInstance{
				ParamSet: ParamSet{
					Key:      ParamKey{Kind: KindAPS, Layer: n.Header.LayerID, ID: id, APSType: typ},
					NALIndex: n.Index,
					AU:       n.AUIndex,
					Offset:   n.Offset,
					NALType:  n.Header.Type,
				},
			}
			if err != nil {
				inst.ParseErr = err.Error()
			}
			a.addInstance(inst)
		}
	}
}

func (a *analyzer) addInstance(inst *psInstance) {
	inst.Instance = len(a.instances)
	inst.active = make(map[int]bool)
	a.instances = append(a.instances, inst)
	a.byKey[inst.Key] = append(a.byKey[inst.Key], inst)
}

func (a *analyzer) walkUses() {
	for i := range a.nals {
		n := &a.nals[i]
		switch n.Header.Type {
		case NALPH:
			a.usePictureHeader(n)
		case NALTrail, NALSTSA, NALRADL, NALRASL, NALIDRWRADL, NALIDRNLP, NALCRA, NALGDR:
			a.useSlice(n)
		}
	}
}

func (a *analyzer) usePictureHeader(n *NALUnit) {
	br := newBitReader(n.RBSP)
	ph, err := parsePictureHeaderPrefix(br)
	if err != nil {
		a.addViolation("malformed_picture_header", n.AUIndex, n.Index, ParamKey{}, "", err.Error())
		return
	}
	ctx := a.resolvePictureContext(n, ph, "picture_header")
	if ctx == nil {
		return
	}
	if err := parsePictureHeaderRemainder(br, ph, ctx.sps, ctx.pps, "picture_header"); err != nil {
		a.addViolation("malformed_picture_header", n.AUIndex, n.Index, ParamKey{Kind: KindPPS, Layer: n.Header.LayerID, ID: ph.ppsID}, "", err.Error())
	}
	a.recordAPSRefs(n, ctx.ph.aps)
	a.setPHContext(n.AUIndex, n.Header.LayerID, ctx)
}

func (a *analyzer) resolvePictureContext(n *NALUnit, ph *pictureHeaderInfo, via string) *phContext {
	ppsKey := ParamKey{Kind: KindPPS, Layer: n.Header.LayerID, ID: ph.ppsID}
	ppsInst := a.useParam(n, "PH", nil, ppsKey, via)
	if ppsInst == nil {
		return nil
	}
	a.markActive(ppsInst, n.AUIndex)
	ppsID := ppsInst.Key.ID
	setAUID(a.auInfoPointer(n.AUIndex), &ppsID, nil)
	spsKey := ParamKey{Kind: KindSPS, Layer: ppsInst.Key.Layer, ID: ppsInst.spsID}
	spsInst := a.useParam(n, ppsInst.Key.String(), &ppsInst.Instance, spsKey, "pps->sps")
	if spsInst == nil {
		return nil
	}
	a.markActive(spsInst, n.AUIndex)
	setAUID(a.auInfoPointer(n.AUIndex), nil, &spsInst.Key.ID)
	sps, pps, err := a.parsePPSFor(ppsInst, spsInst)
	if err != nil {
		a.addViolation("malformed_parameter_set", n.AUIndex, n.Index, ppsInst.Key, "pps->sps", err.Error())
		return nil
	}
	return &phContext{ph: ph, sps: sps, pps: pps}
}

func (a *analyzer) parsePPSFor(ppsInst, spsInst *psInstance) (*spsInfo, *ppsInfo, error) {
	if ppsInst == nil || spsInst == nil || spsInst.sps == nil {
		if ppsInst == nil {
			return nil, nil, fmt.Errorf("PPS is unavailable")
		}
		return nil, nil, fmt.Errorf("SPS#%d is unavailable for %s", ppsInst.spsID, ppsInst.Key)
	}
	key := ppsCacheKey{pps: ppsInst.Instance, sps: spsInst.Instance}
	if cached, ok := a.ppsCache[key]; ok {
		return spsInst.sps, cached.info, cached.err
	}
	pps, err := parsePPS(a.nals[ppsInst.NALIndex].RBSP, spsInst.sps)
	a.ppsCache[key] = ppsCacheEntry{info: pps, err: err}
	if err != nil {
		ppsInst.ParseErr = err.Error()
		return spsInst.sps, nil, err
	}
	ppsInst.pps = pps
	return spsInst.sps, pps, nil
}

func (a *analyzer) useSlice(n *NALUnit) {
	embedded := firstSliceFlag(n.RBSP)
	var ctx *phContext
	if !embedded {
		ctx = a.phContext(n.AUIndex, n.Header.LayerID)
		if ctx == nil {
			a.addViolation("missing_picture_header", n.AUIndex, n.Index, ParamKey{}, "", "slice has no PH NAL and does not embed a picture header")
			return
		}
	}
	var embeddedCtx *phContext
	resolver := paramResolver(func(ppsID uint8) (*spsInfo, *ppsInfo) {
		ph := &pictureHeaderInfo{ppsID: ppsID}
		embeddedCtx = a.resolvePictureContext(n, ph, "slice_header.picture_header")
		if embeddedCtx == nil {
			return nil, nil
		}
		return embeddedCtx.sps, embeddedCtx.pps
	})
	sh, err := parseSliceHeader(n.RBSP, ptrPH(ctx), ptrSPS(ctx), ptrPPS(ctx), n.Header.Type, resolver)
	if err != nil {
		if embeddedCtx == nil && embedded && sh != nil {
			return
		}
		a.addViolation("malformed_slice_header", n.AUIndex, n.Index, ParamKey{}, "", err.Error())
	}
	if sh == nil {
		return
	}
	if embedded && embeddedCtx != nil {
		a.setPHContext(n.AUIndex, n.Header.LayerID, embeddedCtx)
	}
	a.recordAPSRefs(n, sh.aps)
}

func (a *analyzer) recordAPSRefs(n *NALUnit, uses []APSUse) {
	if len(uses) == 0 {
		return
	}
	au := a.auInfoPointer(n.AUIndex)
	seen := make(map[string]bool)
	for _, use := range uses {
		from := "PH"
		if strings.HasPrefix(use.Via, "slice_header") {
			from = "SH"
		}
		key := ParamKey{Kind: KindAPS, Layer: n.Header.LayerID, ID: use.ID, APSType: use.Type}
		inst := a.useParam(n, from, nil, key, use.Via)
		if inst != nil {
			a.markActive(inst, n.AUIndex)
		}
		dedupe := fmt.Sprintf("%s/%d/%s", use.Type, use.ID, use.Via)
		if au != nil && !seen[dedupe] {
			seen[dedupe] = true
			au.APS = append(au.APS, APSUse{Type: use.Type, ID: use.ID, Via: use.Via})
		}
	}
}

func (a *analyzer) useParam(n *NALUnit, from string, fromInstance *int, key ParamKey, via string) *psInstance {
	inst, futureInst := a.resolve(key, n.Index)
	ref := Reference{
		FromAU:       n.AUIndex,
		FromNAL:      n.Index,
		From:         from,
		FromInstance: fromInstance,
		To:           key,
		Via:          via,
	}
	switch {
	case inst != nil:
		r := inst.Ref()
		ref.Resolved = &r
	case futureInst != nil:
		ref.Future = true
		ref.Message = fmt.Sprintf("AU %d references %s before its definition at AU %d", n.AUIndex, key, futureInst.AU)
		a.addViolation("future_parameter_set", n.AUIndex, n.Index, key, via, ref.Message)
	default:
		ref.Missing = true
		ref.Message = fmt.Sprintf("AU %d references %s, which is never defined", n.AUIndex, key)
		a.addViolation("missing_parameter_set", n.AUIndex, n.Index, key, via, ref.Message)
	}
	a.refs = append(a.refs, ref)
	return inst
}

func (a *analyzer) resolve(key ParamKey, beforeNAL int) (*psInstance, *psInstance) {
	var active, future *psInstance
	for _, inst := range a.byKey[key] {
		if inst.NALIndex <= beforeNAL {
			active = inst
		} else if future == nil {
			future = inst
		}
	}
	return active, future
}

func (a *analyzer) markActive(inst *psInstance, au int) {
	if inst == nil {
		return
	}
	inst.active[au] = true
	if a.activeByAU[au] == nil {
		a.activeByAU[au] = make(map[int]bool)
	}
	a.activeByAU[au][inst.Instance] = true
}

func (a *analyzer) setPHContext(au int, layer uint8, ctx *phContext) {
	if ctx == nil {
		return
	}
	if a.phByAU[au] == nil {
		a.phByAU[au] = make(map[uint8]*phContext)
	}
	a.phByAU[au][layer] = ctx
}

func (a *analyzer) phContext(au int, layer uint8) *phContext {
	if m := a.phByAU[au]; m != nil {
		return m[layer]
	}
	return nil
}

func (a *analyzer) auInfoPointer(au int) *AUInfo {
	if au < 0 || au >= len(a.auInfo) {
		return nil
	}
	return &a.auInfo[au]
}

func (a *analyzer) addViolation(code string, au, nal int, key ParamKey, via, message string) {
	v := Violation{Code: code, AU: au, NAL: nal, Param: key, Via: via, Message: message}
	a.violations = append(a.violations, v)
	if info := a.auInfoPointer(au); info != nil {
		info.Violations = append(info.Violations, len(a.violations)-1)
		switch code {
		case "future_parameter_set", "missing_parameter_set", "missing_picture_header":
			info.Early = true
		}
	}
}

func (a *analyzer) buildReport() *Report {
	report := &Report{
		AccessUnits: a.auInfo,
		References:  a.refs,
		Violations:  a.violations,
	}
	for _, inst := range a.instances {
		aus := make([]int, 0, len(inst.active))
		for au := range inst.active {
			aus = append(aus, au)
		}
		sort.Ints(aus)
		inst.Intervals = coalesceAUs(aus)
		report.ParamSets = append(report.ParamSets, inst.ParamSet)
	}
	for au := range a.activeByAU {
		if au < 0 || au >= len(report.AccessUnits) {
			continue
		}
		refs := make([]InstanceRef, 0, len(a.activeByAU[au]))
		for instance := range a.activeByAU[au] {
			refs = append(refs, a.instances[instance].Ref())
		}
		sort.Slice(refs, func(i, j int) bool {
			if refs[i].Kind != refs[j].Kind {
				return refs[i].Kind < refs[j].Kind
			}
			if refs[i].ID != refs[j].ID {
				return refs[i].ID < refs[j].ID
			}
			if refs[i].APSType != refs[j].APSType {
				return refs[i].APSType < refs[j].APSType
			}
			return refs[i].Instance < refs[j].Instance
		})
		report.AccessUnits[au].Active = refs
	}
	return report
}

func coalesceAUs(aus []int) []Interval {
	if len(aus) == 0 {
		return nil
	}
	out := []Interval{{StartAU: aus[0], EndAU: aus[0] + 1}}
	for _, au := range aus[1:] {
		last := &out[len(out)-1]
		if au == last.EndAU {
			last.EndAU++
		} else {
			out = append(out, Interval{StartAU: au, EndAU: au + 1})
		}
	}
	return out
}

func setAUID(au *AUInfo, ppsID, spsID *uint8) {
	if au == nil {
		return
	}
	if ppsID != nil {
		v := *ppsID
		au.PPS = &v
	}
	if spsID != nil {
		v := *spsID
		au.SPS = &v
	}
}

func ptrPH(ctx *phContext) *pictureHeaderInfo {
	if ctx == nil {
		return nil
	}
	return ctx.ph
}

func ptrSPS(ctx *phContext) *spsInfo {
	if ctx == nil {
		return nil
	}
	return ctx.sps
}

func ptrPPS(ctx *phContext) *ppsInfo {
	if ctx == nil {
		return nil
	}
	return ctx.pps
}
