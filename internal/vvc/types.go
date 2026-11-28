package vvc

import (
	"fmt"
	"strings"
)

type NALType uint8

const (
	NALTrail     NALType = 0
	NALSTSA      NALType = 1
	NALRADL      NALType = 2
	NALRASL      NALType = 3
	NALIDRWRADL  NALType = 7
	NALIDRNLP    NALType = 8
	NALCRA       NALType = 9
	NALGDR       NALType = 10
	NALOPI       NALType = 12
	NALDCI       NALType = 13
	NalVPS       NALType = 14
	NalSPS       NALType = 15
	NalPPS       NALType = 16
	NALPrefixAPS NALType = 17
	NALSuffixAPS NALType = 18
	NALPH        NALType = 19
	NALAUD       NALType = 20
	NALEOS       NALType = 21
	NALEOB       NALType = 22
	NALPrefixSEI NALType = 23
	NALSuffixSEI NALType = 24
)

func (t NALType) IsVCL() bool {
	return t <= 11
}

func (t NALType) String() string {
	switch t {
	case NALTrail:
		return "TRAIL"
	case NALSTSA:
		return "STSA"
	case NALRADL:
		return "RADL"
	case NALRASL:
		return "RASL"
	case NALIDRWRADL:
		return "IDR_W_RADL"
	case NALIDRNLP:
		return "IDR_N_LP"
	case NALCRA:
		return "CRA"
	case NALGDR:
		return "GDR"
	case NALOPI:
		return "OPI"
	case NALDCI:
		return "DCI"
	case NalVPS:
		return "VPS"
	case NalSPS:
		return "SPS"
	case NalPPS:
		return "PPS"
	case NALPrefixAPS:
		return "PREFIX_APS"
	case NALSuffixAPS:
		return "SUFFIX_APS"
	case NALPH:
		return "PH"
	case NALAUD:
		return "AUD"
	case NALEOS:
		return "EOS"
	case NALEOB:
		return "EOB"
	case NALPrefixSEI:
		return "PREFIX_SEI"
	case NALSuffixSEI:
		return "SUFFIX_SEI"
	default:
		return fmt.Sprintf("NAL_%d", uint8(t))
	}
}

type ParameterKind string

const (
	KindPPS ParameterKind = "PPS"
	KindSPS ParameterKind = "SPS"
	KindAPS ParameterKind = "APS"
)

type APSType string

const (
	APSALF     APSType = "ALF"
	APSLMCS    APSType = "LMCS"
	APSScaling APSType = "SCALING"
)

func (t APSType) String() string {
	if t == "" {
		return ""
	}
	return string(t)
}

type ParamKey struct {
	Kind    ParameterKind `json:"kind"`
	Layer   uint8         `json:"layer"`
	ID      uint8         `json:"id"`
	APSType APSType       `json:"apsType,omitempty"`
}

func (k ParamKey) String() string {
	if k.Kind == KindAPS {
		return fmt.Sprintf("%s(%s)#%d@L%d", k.Kind, k.APSType, k.ID, k.Layer)
	}
	return fmt.Sprintf("%s#%d@L%d", k.Kind, k.ID, k.Layer)
}

func apsTypeFromCode(code uint8) (APSType, bool) {
	switch code {
	case 0:
		return APSALF, true
	case 1:
		return APSLMCS, true
	case 2:
		return APSScaling, true
	default:
		return "", false
	}
}

type NALHeader struct {
	ForbiddenZero bool    `json:"forbiddenZero"`
	ReservedZero  bool    `json:"reservedZero"`
	LayerID       uint8   `json:"layerId"`
	Type          NALType `json:"type"`
	TemporalID    uint8   `json:"temporalId"`
}

type NALUnit struct {
	Index               int       `json:"index"`
	Offset              int       `json:"offset"`
	Size                int       `json:"size"`
	Header              NALHeader `json:"header"`
	AUIndex             int       `json:"auIndex"`
	RBSP                []byte    `json:"-"`
	firstSliceInPicture bool
}

type ParamSet struct {
	Instance  int        `json:"instance"`
	Key       ParamKey   `json:"key"`
	NALIndex  int        `json:"nalIndex"`
	AU        int        `json:"au"`
	Offset    int        `json:"offset"`
	NALType   NALType    `json:"nalType"`
	ParseErr  string     `json:"parseError,omitempty"`
	Intervals []Interval `json:"activationIntervals"`
}

type Interval struct {
	StartAU int `json:"startAU"`
	EndAU   int `json:"endAUExclusive"`
}

type InstanceRef struct {
	Instance int           `json:"instance"`
	Kind     ParameterKind `json:"kind"`
	ID       uint8         `json:"id"`
	APSType  APSType       `json:"apsType,omitempty"`
	Layer    uint8         `json:"layer"`
	AU       int           `json:"definedAU"`
}

func (p *ParamSet) Ref() InstanceRef {
	return InstanceRef{
		Instance: p.Instance,
		Kind:     p.Key.Kind,
		ID:       p.Key.ID,
		APSType:  p.Key.APSType,
		Layer:    p.Key.Layer,
		AU:       p.AU,
	}
}

type Reference struct {
	FromAU       int          `json:"fromAU"`
	FromNAL      int          `json:"fromNAL"`
	From         string       `json:"from"`
	FromInstance *int         `json:"fromInstance,omitempty"`
	To           ParamKey     `json:"to"`
	Via          string       `json:"via"`
	Resolved     *InstanceRef `json:"resolved,omitempty"`
	Future       bool         `json:"future"`
	Missing      bool         `json:"missing"`
	Message      string       `json:"message,omitempty"`
}

type Violation struct {
	Code    string   `json:"code"`
	AU      int      `json:"au"`
	NAL     int      `json:"nal"`
	Param   ParamKey `json:"parameterSet"`
	Via     string   `json:"via"`
	Message string   `json:"message"`
}

type AUInfo struct {
	Index      int           `json:"index"`
	Offset     int           `json:"offset"`
	PPS        *uint8        `json:"ppsId,omitempty"`
	SPS        *uint8        `json:"spsId,omitempty"`
	APS        []APSUse      `json:"apsUses,omitempty"`
	Active     []InstanceRef `json:"active,omitempty"`
	Early      bool          `json:"beforeActivation"`
	Violations []int         `json:"violationIndexes,omitempty"`
}

type APSUse struct {
	Type APSType `json:"type"`
	ID   uint8   `json:"id"`
	Via  string  `json:"via"`
}

type Report struct {
	Format      string      `json:"format"`
	AccessUnits []AUInfo    `json:"accessUnits"`
	ParamSets   []ParamSet  `json:"parameterSets"`
	References  []Reference `json:"references"`
	Violations  []Violation `json:"violations"`
}

func (r *Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "VVC parameter-set timeline: %d AU(s), %d parameter set(s), %d violation(s)\n",
		len(r.AccessUnits), len(r.ParamSets), len(r.Violations))
	for _, au := range r.AccessUnits {
		b.WriteString("AU ")
		fmt.Fprintf(&b, "%d: ", au.Index)
		if au.PPS != nil {
			fmt.Fprintf(&b, "PPS#%d ", *au.PPS)
		}
		if au.SPS != nil {
			fmt.Fprintf(&b, "SPS#%d ", *au.SPS)
		}
		if len(au.APS) > 0 {
			b.WriteString("APS[")
			for i, use := range au.APS {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, "%s#%d", use.Type, use.ID)
			}
			b.WriteString("] ")
		}
		if au.Early {
			b.WriteString("[before activation] ")
		}
		b.WriteString("\n")
	}
	for _, ps := range r.ParamSets {
		fmt.Fprintf(&b, "%s from AU%d active ", ps.Key, ps.AU)
		if len(ps.Intervals) == 0 {
			b.WriteString("<never>")
		}
		for i, in := range ps.Intervals {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "[%d,%d)", in.StartAU, in.EndAU)
		}
		b.WriteString("\n")
	}
	if len(r.References) > 0 {
		b.WriteString("Dependencies:\n")
		for _, ref := range r.References {
			fmt.Fprintf(&b, "  AU%d NAL%d %s -> %s via %s", ref.FromAU, ref.FromNAL, ref.From, ref.To, ref.Via)
			switch {
			case ref.Future:
				b.WriteString(" [future]")
			case ref.Missing:
				b.WriteString(" [missing]")
			}
			b.WriteString("\n")
		}
	}
	for _, v := range r.Violations {
		fmt.Fprintf(&b, "! AU%d NAL%d %s: %s\n", v.AU, v.NAL, v.Code, v.Message)
	}
	return b.String()
}
