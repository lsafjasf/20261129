package hevc

import (
	"errors"
	"fmt"
)

const (
	SEIRecoveryPoint             = 6
	SEITemporalMCTS              = 139
	SEIMCTSExtractionInfoSets    = 158
	SEIMCTSExtractionInfoNesting = 159
)

type SEIMessage struct {
	Type    int
	Payload []byte
	Nested  []SEIMessage
	MCTS    *TemporalMCTS
	Extract *ExtractionInfo
	Recover *RecoveryPoint
}

type TileRect struct {
	TopLeft     uint32
	BottomRight uint32
}

type MCTSSet struct {
	ID               uint32
	Display          bool
	TileRects        []TileRect
	ExactSampleMatch *bool
	TierLevelPresent bool
	TierFlag         bool
	LevelIDC         uint8
}

type TemporalMCTS struct {
	MCAllTilesExactMatch  bool
	EachTileOneTileSet    bool
	LimitedTileSetDisplay bool
	Sets                  []MCTSSet
	MaxTierLevelPresent   bool
	MaxTierFlag           bool
	MaxLevelIDC           uint8
}

type ReplacementPPS struct {
	TemporalIDPlus1 uint8
	RBSP            []byte
	Parsed          *PPS
}

type ExtractionInfoSet struct {
	MCTSSets        [][]uint32
	SliceReordering bool
	OutputAddresses []uint32
	VPSRBSP         [][]byte
	SPSRBSP         [][]byte
	PPS             []ReplacementPPS
	ReplacementSPS  []*SPS
}

type ExtractionInfo struct {
	Sets []ExtractionInfoSet
}

type RecoveryPoint struct {
	RecoveryFrameCnt   uint32
	ExactMatchFlag     bool
	BrokenLinkFlag     bool
	ChangingSliceGroup uint8
}

func ParseSEI(rbsp []byte) ([]SEIMessage, error) {
	r := NewBitReader(rbsp)
	var out []SEIMessage
	for r.MoreRBSPData() {
		msg, err := parseSEIMessage(r, true)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, nil
}

func parseSEIMessage(r *BitReader, withPayload bool) (SEIMessage, error) {
	var msg SEIMessage
	payloadType, err := readSEIValue(r)
	if err != nil {
		return msg, err
	}
	payloadSize, err := readSEIValue(r)
	if err != nil {
		return msg, err
	}
	if payloadSize > uint64(r.Remaining()/8) {
		return msg, fmt.Errorf("SEI type %d payload size %d exceeds NAL", payloadType, payloadSize)
	}
	msg.Type = int(payloadType)
	if withPayload {
		msg.Payload = make([]byte, payloadSize)
		for i := range msg.Payload {
			v, e := r.Bits(8)
			if e != nil {
				return msg, e
			}
			msg.Payload[i] = byte(v)
		}
	}
	switch msg.Type {
	case SEITemporalMCTS:
		msg.MCTS, err = ParseTemporalMCTS(msg.Payload)
	case SEIMCTSExtractionInfoSets:
		msg.Extract, err = ParseExtractionInfo(msg.Payload)
	case SEIMCTSExtractionInfoNesting:
		msg.Nested, err = ParseMCTSNesting(msg.Payload)
	case SEIRecoveryPoint:
		msg.Recover, err = ParseRecoveryPoint(msg.Payload)
	}
	if err != nil {
		return msg, fmt.Errorf("SEI type %d: %w", msg.Type, err)
	}
	return msg, nil
}

func readSEIValue(r *BitReader) (uint64, error) {
	var v uint64
	for {
		b, err := r.Bits(8)
		if err != nil {
			return 0, err
		}
		if b == 0xff {
			v += 255
			continue
		}
		v += b
		return v, nil
	}
}

func ParseTemporalMCTS(payload []byte) (*TemporalMCTS, error) {
	r := NewBitReader(payload)
	m := &TemporalMCTS{}
	var err error
	if m.MCAllTilesExactMatch, err = readBool(r); err != nil {
		return nil, err
	}
	if m.EachTileOneTileSet, err = readBool(r); err != nil {
		return nil, err
	}
	if m.EachTileOneTileSet {
		if m.MaxTierLevelPresent, err = readBool(r); err != nil {
			return nil, err
		}
		if m.MaxTierLevelPresent {
			if m.MaxTierFlag, err = readBool(r); err != nil {
				return nil, err
			}
			v, e := r.Bits(8)
			if e != nil {
				return nil, e
			}
			m.MaxLevelIDC = uint8(v)
		}
		return m, nil
	}
	if m.LimitedTileSetDisplay, err = readBool(r); err != nil {
		return nil, err
	}
	numSets, err := r.UE()
	if err != nil {
		return nil, err
	}
	if numSets > 255 {
		return nil, fmt.Errorf("num_sets_in_message_minus1 %d exceeds 255", numSets)
	}
	m.Sets = make([]MCTSSet, numSets+1)
	for i := range m.Sets {
		s := &m.Sets[i]
		if s.ID, err = r.UE(); err != nil {
			return nil, err
		}
		s.Display = true
		if m.LimitedTileSetDisplay {
			if s.Display, err = readBool(r); err != nil {
				return nil, err
			}
		}
		numRects, err := r.UE()
		if err != nil {
			return nil, err
		}
		if numRects > 65535 {
			return nil, fmt.Errorf("unreasonable num_tile_rects_in_set_minus1 %d", numRects)
		}
		s.TileRects = make([]TileRect, numRects+1)
		for j := range s.TileRects {
			if s.TileRects[j].TopLeft, err = r.UE(); err != nil {
				return nil, err
			}
			if s.TileRects[j].BottomRight, err = r.UE(); err != nil {
				return nil, err
			}
		}
		if !m.MCAllTilesExactMatch {
			v, e := readBool(r)
			if e != nil {
				return nil, e
			}
			s.ExactSampleMatch = &v
		}
		if s.TierLevelPresent, err = readBool(r); err != nil {
			return nil, err
		}
		if s.TierLevelPresent {
			if s.TierFlag, err = readBool(r); err != nil {
				return nil, err
			}
			v, e := r.Bits(8)
			if e != nil {
				return nil, e
			}
			s.LevelIDC = uint8(v)
		}
	}
	return m, nil
}

func ParseExtractionInfo(payload []byte) (*ExtractionInfo, error) {
	r := NewBitReader(payload)
	numInfo, err := r.UE()
	if err != nil {
		return nil, err
	}
	if numInfo > 2047 {
		return nil, fmt.Errorf("num_info_sets_minus1 %d exceeds 2047", numInfo)
	}
	e := &ExtractionInfo{Sets: make([]ExtractionInfoSet, numInfo+1)}
	for i := range e.Sets {
		set := &e.Sets[i]
		numMCTSSets, err := r.UE()
		if err != nil {
			return nil, err
		}
		if numMCTSSets > 2047 {
			return nil, fmt.Errorf("num_mcts_sets_minus1 %d exceeds 2047", numMCTSSets)
		}
		set.MCTSSets = make([][]uint32, numMCTSSets+1)
		for j := range set.MCTSSets {
			numMCTS, err := r.UE()
			if err != nil {
				return nil, err
			}
			if numMCTS > 511 {
				return nil, fmt.Errorf("num_mcts_in_set_minus1 %d exceeds 511", numMCTS)
			}
			set.MCTSSets[j] = make([]uint32, numMCTS+1)
			for k := range set.MCTSSets[j] {
				if set.MCTSSets[j][k], err = r.UE(); err != nil {
					return nil, err
				}
			}
		}
		if set.SliceReordering, err = readBool(r); err != nil {
			return nil, err
		}
		if set.SliceReordering {
			numSlices, err := r.UE()
			if err != nil {
				return nil, err
			}
			if numSlices > 1024 {
				return nil, fmt.Errorf("num_slice_segments_minus1 %d exceeds 1024", numSlices)
			}
			set.OutputAddresses = make([]uint32, numSlices+1)
			for j := range set.OutputAddresses {
				if set.OutputAddresses[j], err = r.UE(); err != nil {
					return nil, err
				}
			}
		}
		vpsSizes, err := readRBSPSizes(r, 15)
		if err != nil {
			return nil, err
		}
		spsSizes, err := readRBSPSizes(r, 15)
		if err != nil {
			return nil, err
		}
		numPPS, err := r.UE()
		if err != nil {
			return nil, err
		}
		if numPPS > 63 {
			return nil, fmt.Errorf("num_pps_in_info_set_minus1 %d exceeds 63", numPPS)
		}
		type ppsMeta struct {
			tid  uint8
			size uint32
		}
		metas := make([]ppsMeta, numPPS+1)
		for j := range metas {
			tid, err := r.Bits(3)
			if err != nil {
				return nil, err
			}
			metas[j].tid = uint8(tid)
			if metas[j].size, err = r.UE(); err != nil {
				return nil, err
			}
		}
		if err = readZeroAlignment(r); err != nil {
			return nil, err
		}
		set.VPSRBSP, err = readBytesList(r, vpsSizes)
		if err != nil {
			return nil, err
		}
		set.SPSRBSP, err = readBytesList(r, spsSizes)
		if err != nil {
			return nil, err
		}
		for j := range metas {
			if metas[j].tid == 0 {
				return nil, errors.New("pps_nuh_temporal_id_plus1 is zero")
			}
			b, err := readBytes(r, metas[j].size)
			if err != nil {
				return nil, err
			}
			set.PPS = append(set.PPS, ReplacementPPS{TemporalIDPlus1: metas[j].tid, RBSP: b})
		}
		for _, b := range set.SPSRBSP {
			sps, err := ParseSPS(b)
			if err != nil {
				return nil, fmt.Errorf("replacement SPS: %w", err)
			}
			set.ReplacementSPS = append(set.ReplacementSPS, sps)
		}
		spsByID := make(map[uint32]*SPS, len(set.ReplacementSPS))
		for _, sps := range set.ReplacementSPS {
			spsByID[sps.ID] = sps
		}
		for j := range set.PPS {
			ids, err := ParsePPS(set.PPS[j].RBSP, nil)
			if err != nil {
				return nil, fmt.Errorf("replacement PPS IDs: %w", err)
			}
			sps := spsByID[ids.SPSID]
			if sps == nil {
				return nil, fmt.Errorf("replacement PPS %d references missing SPS %d", ids.ID, ids.SPSID)
			}
			pps, err := ParsePPS(set.PPS[j].RBSP, sps)
			if err != nil {
				return nil, fmt.Errorf("replacement PPS: %w", err)
			}
			set.PPS[j].Parsed = pps
		}
	}
	return e, nil
}

func readRBSPSizes(r *BitReader, max int) ([]uint32, error) {
	n, err := r.UE()
	if err != nil {
		return nil, err
	}
	if n > uint32(max) {
		return nil, fmt.Errorf("RBSP list length %d exceeds %d", n+1, max+1)
	}
	sizes := make([]uint32, n+1)
	for i := range sizes {
		if sizes[i], err = r.UE(); err != nil {
			return nil, err
		}
	}
	return sizes, nil
}

func readBytesList(r *BitReader, sizes []uint32) ([][]byte, error) {
	out := make([][]byte, len(sizes))
	for i, size := range sizes {
		b, err := readBytes(r, size)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

func readBytes(r *BitReader, n uint32) ([]byte, error) {
	if uint64(n)*8 > uint64(r.Remaining()) {
		return nil, ErrUnexpectedEOF
	}
	out := make([]byte, n)
	for i := range out {
		v, err := r.Bits(8)
		if err != nil {
			return nil, err
		}
		out[i] = byte(v)
	}
	return out, nil
}

func readZeroAlignment(r *BitReader) error {
	for !r.ByteAligned() {
		b, err := r.Bit()
		if err != nil {
			return err
		}
		if b != 0 {
			return errors.New("alignment padding bit is not zero")
		}
	}
	return nil
}

func ParseMCTSNesting(payload []byte) ([]SEIMessage, error) {
	r := NewBitReader(payload)
	all, err := readBool(r)
	if err != nil {
		return nil, err
	}
	if !all {
		n, err := r.UE()
		if err != nil {
			return nil, err
		}
		if n > 511 {
			return nil, fmt.Errorf("num_associated_mcts_minus1 %d exceeds 511", n)
		}
		for i := uint32(0); i <= n; i++ {
			if _, err = r.UE(); err != nil {
				return nil, err
			}
		}
	}
	if _, err = r.UE(); err != nil {
		return nil, err
	}
	if err = readZeroAlignment(r); err != nil {
		return nil, err
	}
	var messages []SEIMessage
	for r.Remaining() >= 16 {
		msg, err := parseSEIMessage(r, true)
		if err != nil {
			return nil, err
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

func ParseRecoveryPoint(payload []byte) (*RecoveryPoint, error) {
	r := NewBitReader(payload)
	p := &RecoveryPoint{}
	var err error
	if p.RecoveryFrameCnt, err = r.UE(); err != nil {
		return nil, err
	}
	if p.ExactMatchFlag, err = readBool(r); err != nil {
		return nil, err
	}
	if p.BrokenLinkFlag, err = readBool(r); err != nil {
		return nil, err
	}
	v, err := r.Bits(2)
	if err != nil {
		return nil, err
	}
	p.ChangingSliceGroup = uint8(v)
	return p, nil
}
