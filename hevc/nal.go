package hevc

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	NALTrailN = 0
	NALTrailR = 1
	NALTSAN   = 2
	NALTSAR   = 3
	NALSTSAN  = 4
	NALSTSAR  = 5
	NALRADLN  = 6
	NALRADLR  = 7
	NALRASLN  = 8
	NALRASLR  = 9

	NALBLAWLP   = 16
	NALBLAWRADL = 17
	NALBLANLP   = 18
	NALIDRWRADL = 19
	NALIDRNLP   = 20
	NALCRA      = 21

	NALVPS       = 32
	NALSPS       = 33
	NALPPS       = 34
	NALAUD       = 35
	NALEOS       = 36
	NALEOB       = 37
	NALFD        = 38
	NALPrefixSEI = 39
	NALSuffixSEI = 40
)

type NALUnit struct {
	Index         int
	StartCodeLen  int
	PayloadOffset int
	EndOffset     int
	Header        NALHeader
	Raw           []byte
}

type NALHeader struct {
	ForbiddenZero bool
	Type          uint8
	LayerID       uint8
	TemporalID    uint8
}

func ParseNALHeader(raw []byte) (NALHeader, error) {
	if len(raw) < 2 {
		return NALHeader{}, errors.New("NAL unit is shorter than two bytes")
	}
	h := NALHeader{
		ForbiddenZero: raw[0]&0x80 != 0,
		Type:          (raw[0] >> 1) & 0x3f,
		LayerID:       ((raw[0] & 1) << 5) | (raw[1] >> 3),
		TemporalID:    raw[1] & 7,
	}
	if h.TemporalID == 0 {
		return NALHeader{}, errors.New("nuh_temporal_id_plus1 is zero")
	}
	return h, nil
}

func (h NALHeader) VCL() bool { return h.Type <= 31 }

func (h NALHeader) IRAP() bool { return h.Type >= NALBLAWLP && h.Type <= 23 }

func (h NALHeader) IDR() bool { return h.Type == NALIDRWRADL || h.Type == NALIDRNLP }

func (h NALHeader) RASL() bool { return h.Type == NALRASLN || h.Type == NALRASLR }

func (h NALHeader) RADL() bool { return h.Type == NALRADLN || h.Type == NALRADLR }

// SplitAnnexB returns NAL payloads without start codes. Offsets refer to data.
func SplitAnnexB(data []byte) ([]NALUnit, error) {
	var units []NALUnit
	i := 0
	for i < len(data) {
		start, scLen := findStartCode(data, i)
		if start < 0 {
			break
		}
		payload := start + scLen
		next, _ := findStartCode(data, payload)
		if next < 0 {
			next = len(data)
		}
		end := trimAnnexBZeros(data, payload, next)
		if end > payload {
			h, err := ParseNALHeader(data[payload:end])
			if err != nil {
				return nil, fmt.Errorf("NAL %d at byte %d: %w", len(units), start, err)
			}
			units = append(units, NALUnit{
				Index:         len(units),
				StartCodeLen:  scLen,
				PayloadOffset: payload,
				EndOffset:     end,
				Header:        h,
				Raw:           data[payload:end],
			})
		}
		i = next
		if next == len(data) {
			break
		}
	}
	if len(units) == 0 {
		return nil, errors.New("no Annex B NAL units found")
	}
	return units, nil
}

func findStartCode(data []byte, from int) (int, int) {
	for i := from; i+3 <= len(data); i++ {
		if data[i] != 0 || data[i+1] != 0 {
			continue
		}
		if data[i+2] == 1 {
			if i > from && data[i-1] == 0 {
				return i - 1, 4
			}
			return i, 3
		}
	}
	return -1, 0
}

func trimAnnexBZeros(data []byte, from, to int) int {
	to = min(to, len(data))
	for to > from && data[to-1] == 0 {
		to--
	}
	return to
}

// RBSP removes emulation-prevention bytes and excludes the two-byte NAL header.
func (n NALUnit) RBSP() ([]byte, error) {
	if len(n.Raw) < 2 {
		return nil, errors.New("NAL unit is shorter than its header")
	}
	return RemoveEmulationPrevention(n.Raw[2:]), nil
}

func RemoveEmulationPrevention(src []byte) []byte {
	dst := make([]byte, 0, len(src))
	zeros := 0
	for _, b := range src {
		if zeros >= 2 && b == 0x03 {
			zeros = 0
			continue
		}
		dst = append(dst, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return dst
}

func AddEmulationPrevention(rbsp []byte) []byte {
	dst := make([]byte, 0, len(rbsp)+len(rbsp)/64)
	zeros := 0
	for _, b := range rbsp {
		if zeros >= 2 && b <= 0x03 {
			dst = append(dst, 0x03)
			zeros = 0
		}
		dst = append(dst, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return dst
}

func MakeNAL(header NALHeader, rbsp []byte) []byte {
	first := (header.Type << 1) | ((header.LayerID >> 5) & 1)
	if header.ForbiddenZero {
		first |= 0x80
	}
	second := (header.LayerID << 3) | (header.TemporalID & 7)
	out := []byte{first, second}
	return append(out, AddEmulationPrevention(rbsp)...)
}

func AppendAnnexB(dst []byte, nal []byte) []byte {
	dst = append(dst, 0, 0, 0, 1)
	return append(dst, nal...)
}

func Uint32(b []byte) uint32 {
	if len(b) < 4 {
		var tmp [4]byte
		copy(tmp[4-len(b):], b)
		return binary.BigEndian.Uint32(tmp[:])
	}
	return binary.BigEndian.Uint32(b[:4])
}
