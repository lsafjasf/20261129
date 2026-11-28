package vvc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

type StreamFormat string

const (
	FormatAuto           StreamFormat = "auto"
	FormatAnnexB         StreamFormat = "annexb"
	FormatLengthPrefixed StreamFormat = "length-prefixed"
)

type Options struct {
	Format StreamFormat
}

func Analyze(data []byte) (*Report, error) {
	return AnalyzeWithOptions(data, Options{Format: FormatAuto})
}

func AnalyzeReader(r io.Reader, opts Options) (*Report, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return AnalyzeWithOptions(data, opts)
}

func AnalyzeWithOptions(data []byte, opts Options) (*Report, error) {
	format := opts.Format
	if format == "" {
		format = FormatAuto
	}
	var (
		nals []NALUnit
		got  StreamFormat
		err  error
	)
	switch format {
	case FormatAuto:
		if hasAnnexBStartCode(data) {
			got = FormatAnnexB
		} else {
			got = FormatLengthPrefixed
		}
	case FormatAnnexB, FormatLengthPrefixed:
		got = format
	default:
		return nil, fmt.Errorf("unsupported stream format %q", format)
	}
	if got == FormatAnnexB {
		nals, err = splitAnnexB(data)
	} else {
		nals, err = splitLengthPrefixed(data)
	}
	if err != nil {
		return nil, err
	}
	if len(nals) == 0 {
		return nil, errors.New("no VVC NAL units found")
	}
	groupAccessUnits(nals)
	report, err := analyzeTimeline(nals)
	if err != nil {
		return nil, err
	}
	report.Format = string(got)
	return report, nil
}

func hasAnnexBStartCode(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	for i := 0; i+3 < len(data) && i < 64; i++ {
		if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			return true
		}
	}
	return false
}

func splitAnnexB(data []byte) ([]NALUnit, error) {
	type span struct {
		start int
		end   int
	}
	var spans []span
	for i := 0; i+3 <= len(data); {
		scLen := 0
		if i+4 <= len(data) && data[i] == 0 && data[i+1] == 0 && data[i+2] == 0 && data[i+3] == 1 {
			scLen = 4
		} else if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			scLen = 3
		}
		if scLen == 0 {
			i++
			continue
		}
		start := i + scLen
		if len(spans) > 0 && spans[len(spans)-1].end < start {
			spans[len(spans)-1].end = i
		}
		spans = append(spans, span{start: start, end: len(data)})
		i = start
	}
	if len(spans) == 0 {
		return nil, errors.New("missing Annex B start code")
	}
	out := make([]NALUnit, 0, len(spans))
	for _, sp := range spans {
		end := sp.end
		if end-sp.start < 2 {
			continue
		}
		nal, err := makeNALUnit(data[sp.start:end], sp.start, len(out))
		if err != nil {
			return nil, err
		}
		out = append(out, nal)
	}
	return out, nil
}

func splitLengthPrefixed(data []byte) ([]NALUnit, error) {
	out := make([]NALUnit, 0)
	off := 0
	for off+4 <= len(data) {
		n := int(binary.BigEndian.Uint32(data[off : off+4]))
		off += 4
		if n < 2 || off+n > len(data) {
			return nil, fmt.Errorf("invalid length-prefixed NAL at byte %d", off-4)
		}
		nal, err := makeNALUnit(data[off:off+n], off, len(out))
		if err != nil {
			return nil, err
		}
		out = append(out, nal)
		off += n
	}
	if len(out) == 0 {
		return nil, errors.New("no length-prefixed NAL units found")
	}
	if off != len(data) {
		return nil, fmt.Errorf("%d trailing byte(s) after length-prefixed NAL units", len(data)-off)
	}
	return out, nil
}

func makeNALUnit(raw []byte, offset, index int) (NALUnit, error) {
	if len(raw) < 2 {
		return NALUnit{}, fmt.Errorf("NAL %d at byte %d is shorter than its header", index, offset)
	}
	h := NALHeader{
		ForbiddenZero: raw[0]&0x80 != 0,
		ReservedZero:  raw[0]&0x40 != 0,
		LayerID:       raw[0] & 0x3f,
		Type:          NALType(raw[1] >> 3),
		TemporalID:    raw[1] & 0x07,
	}
	if h.ForbiddenZero {
		return NALUnit{}, fmt.Errorf("NAL %d at byte %d has forbidden_zero_bit set", index, offset)
	}
	if h.TemporalID == 0 {
		return NALUnit{}, fmt.Errorf("NAL %d at byte %d has nuh_temporal_id_plus1 equal to 0", index, offset)
	}
	h.TemporalID--
	rbsp := make([]byte, 0, len(raw)-2)
	rbsp = append(rbsp, raw[:2]...)
	rbsp = append(rbsp, removeEmulationPrevention(raw[2:])...)
	return NALUnit{
		Index:  index,
		Offset: offset,
		Size:   len(raw),
		Header: h,
		RBSP:   rbsp[2:],
	}, nil
}

func removeEmulationPrevention(in []byte) []byte {
	out := make([]byte, 0, len(in))
	zeros := 0
	for _, b := range in {
		if zeros >= 2 && b == 3 {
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

func groupAccessUnits(nals []NALUnit) {
	au := -1
	seenVCL := false
	seenPH := false
	for i := range nals {
		n := &nals[i]
		newAU := au < 0
		switch {
		case n.Header.Type == NALAUD:
			newAU = au >= 0
		case n.Header.Type == NALPH:
			newAU = au >= 0 && (seenVCL || seenPH)
		case isPrefixNonVCL(n.Header.Type):
			if seenVCL {
				newAU = true
			}
		case n.Header.Type == NALSuffixAPS:
			newAU = au < 0
		case n.Header.Type.IsVCL():
			n.firstSliceInPicture = firstSliceFlag(n.RBSP)
			newAU = au < 0 || (seenVCL && n.firstSliceInPicture)
		}
		if newAU {
			au++
			seenVCL = false
			seenPH = false
		}
		n.AUIndex = au
		if n.Header.Type == NALPH {
			seenPH = true
		}
		if n.Header.Type.IsVCL() {
			seenVCL = true
		}
	}
}

func isPrefixNonVCL(t NALType) bool {
	switch t {
	case NALOPI, NALDCI, NalVPS, NalSPS, NalPPS, NALPrefixAPS, NALAUD, NALPrefixSEI:
		return true
	default:
		return false
	}
}

func firstSliceFlag(rbsp []byte) bool {
	if len(rbsp) == 0 {
		return false
	}
	return rbsp[0]&0x80 != 0
}
