package hevc

import (
	"fmt"
)

type SEIEvent struct {
	NALIndex int
	Message  SEIMessage
}

type ParsedNAL struct {
	Unit     NALUnit
	SPS      *SPS
	PPS      *PPS
	SEI      []SEIMessage
	Slice    *SliceHeader
	ParseErr error
}

type SliceInfo struct {
	NALIndex int
	NALType  uint8
	Header   *SliceHeader
	PPS      *PPS
	SPS      *SPS
	Grid     *TileGrid
	TileID   uint32
	CTBTs    uint32
}

type Picture struct {
	Index      int
	FirstNAL   int
	LastNAL    int
	Slices     []*SliceInfo
	MCTS       *TemporalMCTS
	Extraction *ExtractionInfo
	Recovery   *RecoveryPoint
	IRAP       bool
}

type Stream struct {
	Data       []byte
	NALs       []ParsedNAL
	SPS        map[uint32]*SPS
	PPS        map[uint32]*PPS
	SEI        []SEIEvent
	Pictures   []*Picture
	MCTS       []SEIEvent
	Extraction []SEIEvent
	Errors     []error
}

func ParseStream(data []byte) (*Stream, error) {
	units, err := SplitAnnexB(data)
	if err != nil {
		return nil, err
	}
	s := &Stream{
		Data: data,
		SPS:  make(map[uint32]*SPS),
		PPS:  make(map[uint32]*PPS),
	}
	var activeMCTS *TemporalMCTS
	var activeExtraction *ExtractionInfo
	var pendingRecovery *RecoveryPoint
	var current *Picture
	for i, unit := range units {
		pn := ParsedNAL{Unit: unit}
		rbsp, rerr := unit.RBSP()
		if rerr != nil {
			pn.ParseErr = rerr
			s.Errors = append(s.Errors, fmt.Errorf("NAL %d: %w", i, rerr))
			s.NALs = append(s.NALs, pn)
			continue
		}
		switch unit.Header.Type {
		case NALSPS:
			sps, err := ParseSPS(rbsp)
			if err != nil {
				pn.ParseErr = err
			} else {
				pn.SPS = sps
				s.SPS[sps.ID] = sps
			}
		case NALPPS:
			ids, err := ParsePPS(rbsp, nil)
			if err == nil {
				if sps := s.SPS[ids.SPSID]; sps != nil {
					var pps *PPS
					pps, err = ParsePPS(rbsp, sps)
					if err == nil {
						pn.PPS = pps
						s.PPS[pps.ID] = pps
					}
				} else {
					err = fmt.Errorf("PPS %d references missing SPS %d", ids.ID, ids.SPSID)
				}
			}
			if err != nil {
				pn.ParseErr = err
			}
		case NALPrefixSEI, NALSuffixSEI:
			messages, err := ParseSEI(rbsp)
			if err != nil {
				pn.ParseErr = err
			} else {
				pn.SEI = messages
				for _, msg := range messages {
					event := SEIEvent{NALIndex: i, Message: msg}
					s.SEI = append(s.SEI, event)
					switch msg.Type {
					case SEITemporalMCTS:
						activeMCTS = msg.MCTS
						s.MCTS = append(s.MCTS, event)
					case SEIMCTSExtractionInfoSets:
						activeExtraction = msg.Extract
						s.Extraction = append(s.Extraction, event)
					case SEIRecoveryPoint:
						pendingRecovery = msg.Recover
					}
				}
			}
		default:
			if unit.Header.VCL() {
				h, err := parseSliceForStream(rbsp, unit, s, i)
				if err != nil {
					pn.ParseErr = err
				} else {
					pn.Slice = h
					info := &SliceInfo{
						NALIndex: i,
						NALType:  unit.Header.Type,
						Header:   h,
						PPS:      s.PPS[h.PPSID],
					}
					if info.PPS != nil {
						info.SPS = info.PPS.SPS
						if info.SPS != nil {
							if grid, gerr := NewTileGrid(info.SPS, info.PPS); gerr == nil {
								info.Grid = grid
								info.CTBTs = grid.CtbAddrRsToTs[h.Address]
								info.TileID = grid.TileIDAtTs[info.CTBTs]
							} else {
								pn.ParseErr = gerr
							}
						}
					}
					if h.FirstSegment {
						current = &Picture{
							Index:      len(s.Pictures),
							FirstNAL:   i,
							LastNAL:    i,
							MCTS:       activeMCTS,
							Extraction: activeExtraction,
							Recovery:   pendingRecovery,
							IRAP:       unit.Header.IRAP(),
						}
						pendingRecovery = nil
						s.Pictures = append(s.Pictures, current)
					} else if current == nil {
						current = &Picture{
							Index:      len(s.Pictures),
							FirstNAL:   i,
							LastNAL:    i,
							MCTS:       activeMCTS,
							Extraction: activeExtraction,
							Recovery:   pendingRecovery,
							IRAP:       unit.Header.IRAP(),
						}
						pendingRecovery = nil
						s.Pictures = append(s.Pictures, current)
						s.Errors = append(s.Errors, fmt.Errorf("NAL %d: first slice in picture is not marked first_slice_segment_in_pic_flag", i))
					}
					current.LastNAL = i
					current.Slices = append(current.Slices, info)
				}
			}
		}
		if pn.ParseErr != nil {
			s.Errors = append(s.Errors, fmt.Errorf("NAL %d: %w", i, pn.ParseErr))
		}
		s.NALs = append(s.NALs, pn)
	}
	return s, nil
}

func parseSliceForStream(rbsp []byte, unit NALUnit, s *Stream, nalIndex int) (*SliceHeader, error) {
	if len(rbsp) == 0 {
		return nil, fmt.Errorf("empty slice RBSP")
	}
	r := NewBitReader(rbsp)
	// Parse PPS id before the full header to select the active parameter set.
	if _, err := r.Bit(); err != nil {
		return nil, err
	}
	if unit.Header.IRAP() {
		if _, err := r.Bit(); err != nil {
			return nil, err
		}
	}
	ppsID, err := r.UE()
	if err != nil {
		return nil, err
	}
	pps := s.PPS[ppsID]
	if pps == nil {
		return nil, fmt.Errorf("slice references missing PPS %d", ppsID)
	}
	return ParseSliceHeader(rbsp, unit.Header.Type, pps, nalIndex)
}
