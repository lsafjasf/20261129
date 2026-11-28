package bdav

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
)

// AccessUnit is a PES packet start discovered in the clip.
type AccessUnit struct {
	PID       uint16 `json:"pid"`
	SPN       uint32 `json:"spn"`
	Offset    int64  `json:"offset"`
	StreamID  byte   `json:"streamId"`
	PESLength uint16 `json:"pesLength"`
	PTS90     PTS90  `json:"pts90"`
	DTS90     PTS90  `json:"dts90,omitempty"`
	HasPTS    bool   `json:"hasPts"`
	HasDTS    bool   `json:"hasDts"`
}

// ClipIndex is the actual access-unit index derived from an M2TS/TS stream.
type ClipIndex struct {
	PacketSize      int          `json:"packetSize"`
	SourcePackets   uint64       `json:"sourcePackets"`
	CompletePackets uint64       `json:"completePackets"`
	TruncatedBytes  int          `json:"truncatedBytes"`
	AccessUnits     []AccessUnit `json:"accessUnits"`
	Issues          []Issue      `json:"issues"`
	issues          []Issue
	byPID           map[uint16][]int
	bySPN           map[uint16]map[uint32]int
	badPackets      map[uint32]string
}

// ScanOptions controls M2TS scanning.
type ScanOptions struct {
	// PacketSize is 192 for BDAV M2TS or 188 for raw TS. Zero auto-detects.
	PacketSize int
	// PIDs limits collection to the listed PIDs. Empty means all PIDs.
	PIDs map[uint16]bool
}

// ScanClip scans a BDAV M2TS or raw MPEG-TS stream.
func ScanClip(r io.Reader, opts ScanOptions) (*ClipIndex, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	packetSize, err := detectPacketSize(br, opts.PacketSize)
	if err != nil {
		return nil, err
	}
	idx := &ClipIndex{
		PacketSize: packetSize,
		byPID:      make(map[uint16][]int),
		bySPN:      make(map[uint16]map[uint32]int),
		badPackets: make(map[uint32]string),
	}
	scanner := &tsScanner{idx: idx, opts: opts, pending: make(map[uint16]*pendingPES)}
	buf := make([]byte, packetSize)
	var spn uint64
	for {
		n, readErr := io.ReadFull(br, buf)
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			if errors.Is(readErr, io.ErrUnexpectedEOF) {
				idx.TruncatedBytes = n
				idx.issues = append(idx.issues, Issue{
					Severity: SeverityError, Code: "clip_truncated",
					Message: fmt.Sprintf("trailing %d bytes do not form a complete %d-byte packet", n, packetSize),
				})
				break
			}
			return nil, fmt.Errorf("bdav: read clip: %w", readErr)
		}
		idx.SourcePackets++
		idx.CompletePackets++
		if spn > math.MaxUint32 {
			return nil, fmt.Errorf("bdav: clip exceeds 32-bit EP-map SPN range")
		}
		scanner.packet(buf, uint32(spn), int64(spn)*int64(packetSize))
		spn++
	}
	scanner.flush()
	idx.buildMaps()
	idx.Issues = append(idx.Issues, idx.issues...)
	return idx, nil
}

// OpenClip opens and scans a clip file.
func OpenClip(path string, opts ScanOptions) (*ClipIndex, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ScanClip(f, opts)
}

func detectPacketSize(br *bufio.Reader, requested int) (int, error) {
	if requested != 0 {
		if requested != SourcePacketSize && requested != TSPacketSize {
			return 0, fmt.Errorf("bdav: unsupported packet size %d (want 192 or 188)", requested)
		}
		return requested, nil
	}
	peek, err := br.Peek(4 * SourcePacketSize)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return 0, fmt.Errorf("bdav: detect packet size: %w", err)
	}
	if len(peek) >= 2*SourcePacketSize+5 && peek[4] == 0x47 && peek[SourcePacketSize+4] == 0x47 {
		return SourcePacketSize, nil
	}
	if len(peek) >= 2*TSPacketSize && peek[0] == 0x47 && peek[TSPacketSize] == 0x47 {
		return TSPacketSize, nil
	}
	if len(peek) > 0 && peek[0] == 0x47 {
		return TSPacketSize, nil
	}
	if len(peek) >= 5 && peek[4] == 0x47 {
		return SourcePacketSize, nil
	}
	return 0, fmt.Errorf("bdav: cannot detect M2TS/TS packet framing")
}

func (idx *ClipIndex) add(au AccessUnit) {
	idx.AccessUnits = append(idx.AccessUnits, au)
	idx.byPID[au.PID] = append(idx.byPID[au.PID], len(idx.AccessUnits)-1)
}

func (idx *ClipIndex) buildMaps() {
	for pid, positions := range idx.byPID {
		m := make(map[uint32]int, len(positions))
		sort.Slice(positions, func(i, j int) bool {
			return idx.AccessUnits[positions[i]].SPN < idx.AccessUnits[positions[j]].SPN
		})
		for _, pos := range positions {
			m[idx.AccessUnits[pos].SPN] = pos
		}
		idx.bySPN[pid] = m
	}
}

// AccessUnitsForPID returns access units in source-packet order.
func (idx *ClipIndex) AccessUnitsForPID(pid uint16) []AccessUnit {
	positions := idx.byPID[pid]
	out := make([]AccessUnit, 0, len(positions))
	for _, pos := range positions {
		out = append(out, idx.AccessUnits[pos])
	}
	return out
}

// AccessUnitAtSPN finds a PES start exactly at spn.
func (idx *ClipIndex) AccessUnitAtSPN(pid uint16, spn uint32) (AccessUnit, bool) {
	m := idx.bySPN[pid]
	if m == nil {
		return AccessUnit{}, false
	}
	pos, ok := m[spn]
	if !ok {
		return AccessUnit{}, false
	}
	return idx.AccessUnits[pos], true
}

// FirstAtOrAfterPTS returns the earliest timestamped AU with PTS >= t.
func (idx *ClipIndex) FirstAtOrAfterPTS(pid uint16, t MediaTime) (AccessUnit, bool) {
	for _, pos := range idx.byPID[pid] {
		au := idx.AccessUnits[pos]
		if au.HasPTS && au.PTS90.MediaTime() >= t {
			return au, true
		}
	}
	return AccessUnit{}, false
}

// LastAtOrBeforePTS returns the latest timestamped AU with PTS <= t.
func (idx *ClipIndex) LastAtOrBeforePTS(pid uint16, t MediaTime) (AccessUnit, bool) {
	var best AccessUnit
	found := false
	for _, pos := range idx.byPID[pid] {
		au := idx.AccessUnits[pos]
		if !au.HasPTS || au.PTS90.MediaTime() > t {
			continue
		}
		best, found = au, true
	}
	return best, found
}

// NearestPTS returns the AU whose presentation time is closest to t, preferring
// the earlier AU on a tie.
func (idx *ClipIndex) NearestPTS(pid uint16, t MediaTime) (AccessUnit, bool) {
	var best AccessUnit
	var bestDelta MediaTime
	found := false
	for _, pos := range idx.byPID[pid] {
		au := idx.AccessUnits[pos]
		if !au.HasPTS {
			continue
		}
		delta := au.PTS90.MediaTime() - t
		if delta < 0 {
			delta = -delta
		}
		if !found || delta < bestDelta {
			best, bestDelta, found = au, delta, true
		}
	}
	return best, found
}

// FirstTimestamped returns the first AU with a PTS for pid.
func (idx *ClipIndex) FirstTimestamped(pid uint16) (AccessUnit, bool) {
	for _, pos := range idx.byPID[pid] {
		if au := idx.AccessUnits[pos]; au.HasPTS {
			return au, true
		}
	}
	return AccessUnit{}, false
}

func (idx *ClipIndex) packetBad(spn uint32) (string, bool) {
	msg, ok := idx.badPackets[spn]
	return msg, ok
}

type pendingPES struct {
	pid    uint16
	spn    uint32
	offset int64
	data   []byte
}

type tsScanner struct {
	idx     *ClipIndex
	opts    ScanOptions
	pending map[uint16]*pendingPES
}

func (s *tsScanner) packet(packet []byte, spn uint32, offset int64) {
	ts := packet
	if len(packet) == SourcePacketSize {
		ts = packet[4:]
	}
	if len(ts) != TSPacketSize || ts[0] != 0x47 {
		s.idx.badPackets[spn] = "missing MPEG-TS sync byte 0x47"
		s.idx.issues = append(s.idx.issues, Issue{
			Severity: SeverityError, Code: "clip_packet_sync", SPN: uint32Ptr(spn),
			Message: "source packet has no MPEG-TS sync byte at byte 4",
		})
		return
	}
	tei := ts[1]&0x80 != 0
	pusi := ts[1]&0x40 != 0
	pid := binary.BigEndian.Uint16(ts[1:3]) & 0x1fff
	if pid == 0x1fff {
		return
	}
	if s.opts.PIDs != nil && !s.opts.PIDs[pid] {
		return
	}
	if tei {
		s.idx.issues = append(s.idx.issues, Issue{
			Severity: SeverityWarning, Code: "clip_transport_error", PID: uint16Ptr(pid),
			SPN: uint32Ptr(spn), Message: "transport_error_indicator is set",
		})
	}
	afc := (ts[3] >> 4) & 0x03
	if afc == 0 || afc == 2 {
		if pusi {
			s.finishPending(pid)
		}
		return
	}
	payloadOff := 4
	if afc == 3 {
		adaptLen := int(ts[4])
		payloadOff = 5 + adaptLen
		if payloadOff > len(ts) {
			s.finishPending(pid)
			return
		}
	}
	payload := ts[payloadOff:]
	if pusi {
		s.finishPending(pid)
		if !isPESPrefix(payload) {
			return
		}
		p := &pendingPES{pid: pid, spn: spn, offset: offset, data: append([]byte(nil), payload...)}
		s.pending[pid] = p
		s.tryFinish(p)
		return
	}
	if p := s.pending[pid]; p != nil && len(p.data) < 256 {
		p.data = append(p.data, payload...)
		s.tryFinish(p)
	}
}

func (s *tsScanner) tryFinish(p *pendingPES) {
	h, _, state := parsePESHeader(p.data)
	if state == pesNeedMore {
		return
	}
	s.pending[p.pid] = nil
	if state == pesInvalid {
		return
	}
	au := AccessUnit{
		PID: p.pid, SPN: p.spn, Offset: p.offset,
		StreamID: h.streamID, PESLength: h.pesLength,
		PTS90: h.pts, DTS90: h.dts, HasPTS: h.hasPTS, HasDTS: h.hasDTS,
	}
	s.idx.add(au)
}

func (s *tsScanner) finishPending(pid uint16) {
	p := s.pending[pid]
	if p == nil {
		return
	}
	s.pending[pid] = nil
	h, _, state := parsePESHeader(p.data)
	if state != pesOK {
		return
	}
	s.idx.add(AccessUnit{
		PID: p.pid, SPN: p.spn, Offset: p.offset,
		StreamID: h.streamID, PESLength: h.pesLength,
		PTS90: h.pts, DTS90: h.dts, HasPTS: h.hasPTS, HasDTS: h.hasDTS,
	})
}

func (s *tsScanner) flush() {
	for pid := range s.pending {
		s.finishPending(pid)
	}
}

func isPESPrefix(payload []byte) bool {
	prefix := []byte{0, 0, 1}
	for i := 0; i < len(payload) && i < len(prefix); i++ {
		if payload[i] != prefix[i] {
			return false
		}
	}
	return len(payload) > 0
}

type pesState int

const (
	pesInvalid pesState = iota
	pesNeedMore
	pesOK
)

type pesHeader struct {
	streamID  byte
	pesLength uint16
	pts       PTS90
	dts       PTS90
	hasPTS    bool
	hasDTS    bool
}

func parsePESHeader(data []byte) (pesHeader, int, pesState) {
	var h pesHeader
	if len(data) < 6 {
		return h, 6, pesNeedMore
	}
	if data[0] != 0 || data[1] != 0 || data[2] != 1 {
		return h, 0, pesInvalid
	}
	h.streamID = data[3]
	h.pesLength = binary.BigEndian.Uint16(data[4:6])
	if len(data) < 9 {
		return h, 9, pesNeedMore
	}
	optional := data[6]&0xc0 == 0x80
	if !optional {
		return h, 6, pesOK
	}
	hdrLen := int(data[8])
	need := 9 + hdrLen
	if need > 1024 {
		return h, need, pesInvalid
	}
	if len(data) < need {
		return h, need, pesNeedMore
	}
	flags := data[7] >> 6
	if flags&0x02 != 0 {
		if hdrLen < 5 {
			return h, need, pesInvalid
		}
		pts, ok := decodePESTimestamp(data[9:14])
		if ok {
			h.pts, h.hasPTS = PTS90(pts), true
		}
		if flags&0x01 != 0 && hdrLen >= 10 {
			dts, ok := decodePESTimestamp(data[14:19])
			if ok {
				h.dts, h.hasDTS = PTS90(dts), true
			}
		}
	}
	return h, need, pesOK
}

func decodePESTimestamp(b []byte) (uint64, bool) {
	if len(b) < 5 {
		return 0, false
	}
	v := uint64(b[0]&0x0e)<<29 |
		uint64(b[1])<<22 |
		uint64(b[2]&0xfe)<<14 |
		uint64(b[3])<<7 |
		uint64(b[4]&0xfe)>>1
	return v, true
}
