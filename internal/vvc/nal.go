package vvc

import "fmt"

// NAL unit types (H.266 Table 5, subset).
const (
	NalTRAIL     = 0
	NalSTSA      = 1
	NalRADL      = 2
	NalRASL      = 3
	NalIDRWRADL  = 7
	NalIDRNLP    = 8
	NalCRA       = 9
	NalGDR       = 10
	NalOPI       = 12
	NalDCI       = 13
	NalVPS       = 14
	NalSPS       = 15
	NalPPS       = 16
	NalPrefixAPS = 17
	NalSuffixAPS = 18
	NalPH        = 19
	NalAUD       = 20
	NalEOS       = 21
	NalEOB       = 22
	NalPrefixSEI = 23
	NalSuffixSEI = 24
	NalFD        = 25
)

var nalTypeNames = map[uint32]string{
	NalTRAIL: "TRAIL_NUT", NalSTSA: "STSA_NUT", NalRADL: "RADL_NUT", NalRASL: "RASL_NUT",
	NalIDRWRADL: "IDR_W_RADL", NalIDRNLP: "IDR_N_LP", NalCRA: "CRA_NUT", NalGDR: "GDR_NUT",
	NalOPI: "OPI_NUT", NalDCI: "DCI_NUT", NalVPS: "VPS_NUT", NalSPS: "SPS_NUT",
	NalPPS: "PPS_NUT", NalPrefixAPS: "PREFIX_APS_NUT", NalSuffixAPS: "SUFFIX_APS_NUT",
	NalPH: "PH_NUT", NalAUD: "AUD_NUT", NalEOS: "EOS_NUT", NalEOB: "EOB_NUT",
	NalPrefixSEI: "PREFIX_SEI_NUT", NalSuffixSEI: "SUFFIX_SEI_NUT", NalFD: "FD_NUT",
}

func NalTypeName(t uint32) string {
	if n, ok := nalTypeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("RSVD/UNSPEC(%d)", t)
}

// IsVCL reports whether the NAL type is a VCL (slice) NAL unit.
func IsVCL(t uint32) bool { return t <= NalRASL || (t >= 4 && t <= 11) }

// IsIRAP reports whether the NAL type is an IRAP picture.
func IsIRAP(t uint32) bool { return t >= NalIDRWRADL && t <= NalCRA }

// NAL is one NAL unit from an Annex B stream.
type NAL struct {
	Type       uint32 // nal_unit_type
	LayerID    uint32 // nuh_layer_id
	TemporalID uint32 // nuh_temporal_id_plus1 - 1
	Header     []byte // 2-byte NAL header
	RBSP       []byte // payload with emulation prevention removed
	Raw        []byte // full NAL unit bytes (header + EBSP), no start code
	Offset     int    // byte offset of start code in source stream
}

// SplitAnnexB splits a byte-stream (Annex B) into NAL units.
func SplitAnnexB(data []byte) ([]*NAL, error) {
	var starts []int
	for i := 0; i+3 <= len(data); i++ {
		if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			starts = append(starts, i)
			i += 2
		}
	}
	if len(starts) == 0 {
		return nil, fmt.Errorf("no Annex B start codes found")
	}
	var nals []*NAL
	for si, s := range starts {
		hdr := s + 3
		end := len(data)
		if si+1 < len(starts) {
			end = starts[si+1]
			for end > hdr && data[end-1] == 0 {
				end--
			}
		}
		if end-hdr < 2 {
			continue
		}
		n, err := parseNAL(data[hdr:end], s)
		if err != nil {
			return nil, err
		}
		nals = append(nals, n)
	}
	return nals, nil
}

func parseNAL(raw []byte, offset int) (*NAL, error) {
	if len(raw) < 2 {
		return nil, fmt.Errorf("nal: unit at offset %d too short", offset)
	}
	// forbidden_zero_bit(1) nuh_reserved_zero_bit(1) nuh_layer_id(6)
	// nal_unit_type(5) nuh_temporal_id_plus1(3)
	b0, b1 := raw[0], raw[1]
	if b0&0x80 != 0 {
		return nil, fmt.Errorf("nal: forbidden_zero_bit set at offset %d", offset)
	}
	if b1&0x7 == 0 {
		return nil, fmt.Errorf("nal: nuh_temporal_id_plus1 is 0 at offset %d", offset)
	}
	n := &NAL{
		LayerID:    uint32(b0 & 0x3f),
		Type:       uint32(b1) >> 3,
		TemporalID: (uint32(b1) & 0x7) - 1,
		Header:     raw[:2],
		Raw:        raw,
		Offset:     offset,
	}
	n.RBSP = EBSPtoRBSP(raw[2:])
	return n, nil
}

// EBSPtoRBSP removes emulation_prevention_three_byte (0x03 after 00 00).
func EBSPtoRBSP(ebsp []byte) []byte {
	out := make([]byte, 0, len(ebsp))
	zeros := 0
	for _, b := range ebsp {
		if zeros >= 2 && b == 0x03 {
			zeros = 0
			continue
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// RBSPtoEBSP inserts emulation_prevention_three_byte where needed.
func RBSPtoEBSP(rbsp []byte) []byte {
	out := make([]byte, 0, len(rbsp)+len(rbsp)/64)
	zeros := 0
	for _, b := range rbsp {
		if zeros >= 2 && b <= 0x03 {
			out = append(out, 0x03)
			zeros = 0
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// MarshalNAL builds a complete Annex B NAL unit (start code + header + EBSP).
func MarshalNAL(nalType uint32, temporalIDPlus1 uint32, rbsp []byte) []byte {
	hdr := []byte{0x00, byte(nalType<<3) | byte(temporalIDPlus1&0x7)}
	out := []byte{0x00, 0x00, 0x00, 0x01}
	out = append(out, hdr...)
	out = append(out, RBSPtoEBSP(rbsp)...)
	return out
}
