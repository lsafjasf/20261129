package teletext

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
)

// ErrNotTransportStream is returned when no aligned 188-byte TS packet exists.
var ErrNotTransportStream = errors.New("teletext: no MPEG transport stream packets found")

const defaultPacketSize = 188

type pidState struct {
	ccSet       bool
	lastCC      byte
	lastPayload []byte
	current     *pesAssembly
}

type pesAssembly struct {
	info        PESPacket
	buf         []byte
	expectedLen int
}

type decoder struct {
	opts     Options
	report   Report
	pids     map[uint16]*pidState
	pages    *pageDecoder
	nextPES  int
	packetSz int
}

// Decode reads an MPEG transport stream from r.
func Decode(r io.Reader) (*Report, error) {
	return DecodeWithOptions(r, Options{})
}

// DecodeBytes decodes an in-memory MPEG transport stream.
func DecodeBytes(data []byte) (*Report, error) {
	return DecodeWithOptions(bytes.NewReader(data), Options{})
}

// DecodeWithOptions decodes an MPEG transport stream with explicit PID or
// packet-size options.
func DecodeWithOptions(r io.Reader, opts Options) (*Report, error) {
	packetSize, err := normalizePacketSize(opts.PacketSize)
	if err != nil {
		return nil, err
	}
	d := &decoder{
		opts:     opts,
		pids:     make(map[uint16]*pidState),
		pages:    newPageDecoder(),
		packetSz: packetSize,
	}
	readErr := d.run(r)
	d.finishAll()
	d.report.Pages = d.pages.result()
	if readErr != nil {
		return &d.report, readErr
	}
	if d.report.TSPackets == 0 {
		return &d.report, ErrNotTransportStream
	}
	return &d.report, nil
}

func normalizePacketSize(size int) (int, error) {
	if size == 0 {
		return defaultPacketSize, nil
	}
	switch size {
	case 188, 192, 204:
		return size, nil
	default:
		return 0, fmt.Errorf("teletext: unsupported TS packet size %d", size)
	}
}

func (d *decoder) run(r io.Reader) error {
	br := bufio.NewReaderSize(r, 4096)
	var offset int64
	for {
		skipped, err := d.align(br)
		offset += int64(skipped)
		d.report.SkippedBytes += int64(skipped)
		if err != nil {
			d.report.BytesRead = offset
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		packet := make([]byte, d.packetSz)
		n, err := io.ReadFull(br, packet)
		offset += int64(n)
		if err != nil {
			d.report.BytesRead = offset
			if errors.Is(err, io.EOF) && n == 0 {
				return nil
			}
			if errors.Is(err, io.ErrUnexpectedEOF) {
				d.addError(nil, "truncated-ts", "truncated transport packet",
					d.report.TSPackets, offset-int64(n))
				return nil
			}
			return err
		}
		d.processTSPacket(packet, d.report.TSPackets, offset-int64(n))
		d.report.TSPackets++
	}
}

func (d *decoder) align(br *bufio.Reader) (int, error) {
	lookahead := d.packetSz * 2
	skipped := 0
	syncAt := 0
	if d.packetSz == 192 {
		syncAt = 4
	}
	for {
		buf, err := br.Peek(lookahead)
		if len(buf) == 0 {
			return skipped, err
		}
		for i, value := range buf {
			if value != 0x47 || i < syncAt {
				continue
			}
			if i+d.packetSz >= len(buf) || buf[i+d.packetSz] == 0x47 {
				start := i - syncAt
				if start > 0 {
					_, _ = br.Discard(start)
					skipped += start
				}
				return skipped, nil
			}
		}
		_, _ = br.Discard(1)
		skipped++
		if err != nil {
			return skipped, err
		}
	}
}

func (d *decoder) processTSPacket(raw []byte, tsIndex int, offset int64) {
	var packet []byte
	switch d.packetSz {
	case 188:
		packet = raw
	case 192:
		packet = raw[4:]
	case 204:
		packet = raw[:188]
	}
	if len(packet) < 188 || packet[0] != 0x47 {
		d.addError(nil, "ts-sync", "transport packet lost sync", tsIndex, offset)
		return
	}

	tei := packet[1]&0x80 != 0
	pusi := packet[1]&0x40 != 0
	pid := uint16(packet[1]&0x1f)<<8 | uint16(packet[2])
	scrambled := packet[3]&0xc0 != 0
	afc := packet[3] >> 4 & 0x03
	cc := packet[3] & 0x0f
	if d.opts.PID != 0 && int(pid) != d.opts.PID {
		return
	}
	if pid == 0x1fff {
		return
	}

	pos := 4
	discontinuity := false
	if afc&0x02 != 0 {
		if pos >= len(packet) {
			d.addError(nil, "ts-header", "missing adaptation field length", tsIndex, offset)
			return
		}
		afLen := int(packet[pos])
		pos++
		if pos+afLen > len(packet) {
			d.addError(nil, "ts-header", "adaptation field exceeds packet", tsIndex, offset)
			return
		}
		if afLen > 0 {
			discontinuity = packet[pos]&0x80 != 0
		}
		pos += afLen
	}
	if afc == 0 || afc == 2 {
		return
	}
	if pos >= len(packet) {
		return
	}
	payload := packet[pos:]
	state := d.pidState(pid)

	if state.ccSet && cc == state.lastCC && bytes.Equal(payload, state.lastPayload) {
		return
	}
	if state.ccSet && !discontinuity && cc != (state.lastCC+1)&0x0f {
		d.addError(currentInfo(state), "ts-continuity",
			fmt.Sprintf("PID %d continuity counter %d after %d", pid, cc, state.lastCC),
			tsIndex, offset)
	}
	state.ccSet = true
	state.lastCC = cc
	state.lastPayload = append(state.lastPayload[:0], payload...)

	if scrambled {
		d.addError(currentInfo(state), "pes-scrambled", "scrambled transport payload", tsIndex, offset)
		return
	}
	if tei {
		d.addError(currentInfo(state), "ts-tei", "transport error indicator set", tsIndex, offset)
	}

	if pusi {
		d.finishPES(state, tsIndex, offset)
		if !d.shouldStartPES(payload) {
			return
		}
		d.startPES(state, pid, tsIndex, offset, payload)
		return
	}
	if state.current == nil {
		return
	}
	state.current.buf = append(state.current.buf, payload...)
	d.finishIfComplete(state, tsIndex, offset)
}

func (d *decoder) shouldStartPES(payload []byte) bool {
	if d.opts.PID != 0 {
		return true
	}
	return len(payload) >= 4 &&
		payload[0] == 0 && payload[1] == 0 && payload[2] == 1 &&
		payload[3] == 0xbd
}

func currentInfo(state *pidState) *PESPacket {
	if state.current == nil {
		return nil
	}
	return &state.current.info
}

func (d *decoder) pidState(pid uint16) *pidState {
	state := d.pids[pid]
	if state == nil {
		state = &pidState{}
		d.pids[pid] = state
	}
	return state
}

func (d *decoder) startPES(state *pidState, pid uint16, tsIndex int, offset int64, payload []byte) {
	d.nextPES++
	info := PESPacket{
		Index:   d.nextPES - 1,
		Number:  d.nextPES,
		PID:     pid,
		TSIndex: tsIndex,
		Offset:  offset,
		Length:  len(payload),
	}
	state.current = &pesAssembly{
		info: info,
		buf:  append([]byte(nil), payload...),
	}
	if len(payload) >= 6 {
		pesLen := int(payload[4])<<8 | int(payload[5])
		if pesLen > 0 {
			state.current.expectedLen = 6 + pesLen
		}
	}
	d.finishIfComplete(state, tsIndex, offset)
}

func (d *decoder) finishIfComplete(state *pidState, tsIndex int, offset int64) {
	asm := state.current
	if asm == nil || asm.expectedLen == 0 || len(asm.buf) < asm.expectedLen {
		return
	}
	if len(asm.buf) > asm.expectedLen {
		d.addError(&asm.info, "pes-length",
			fmt.Sprintf("PES has %d excess byte(s)", len(asm.buf)-asm.expectedLen),
			tsIndex, offset)
		asm.buf = asm.buf[:asm.expectedLen]
	}
	d.finishPES(state, tsIndex, offset)
}

func (d *decoder) finishPES(state *pidState, tsIndex int, offset int64) {
	asm := state.current
	state.current = nil
	if asm == nil {
		return
	}
	if asm.expectedLen > 0 && len(asm.buf) < asm.expectedLen {
		d.addError(&asm.info, "truncated-pes", fmt.Sprintf(
			"PES truncated at %d of %d bytes", len(asm.buf), asm.expectedLen),
			tsIndex, offset)
	}
	d.parsePES(asm)
}

func (d *decoder) finishAll() {
	states := make([]*pidState, 0, len(d.pids))
	for _, state := range d.pids {
		if state.current != nil {
			states = append(states, state)
		}
	}
	sort.Slice(states, func(i, j int) bool {
		return states[i].current.info.Offset < states[j].current.info.Offset
	})
	for _, state := range states {
		d.finishPES(state, d.report.TSPackets, 0)
	}
}

func (d *decoder) addPESError(info *PESPacket, kind, reason string, tsIndex int, offset int64) {
	info.ErrorCount++
	if info.FirstError == "" {
		info.FirstError = reason
	}
	d.addError(info, kind, reason, tsIndex, offset)
}

func (d *decoder) addError(info *PESPacket, kind, reason string, tsIndex int, offset int64) {
	err := PESError{
		Kind:      kind,
		Reason:    reason,
		TSIndex:   tsIndex,
		Offset:    offset,
		PESIndex:  -1,
		PESNumber: 0,
	}
	if info != nil {
		err.PESIndex = info.Index
		err.PESNumber = info.Number
		err.PID = info.PID
	}
	d.report.Errors = append(d.report.Errors, err)
	if d.report.FirstError == nil {
		copy := err
		d.report.FirstError = &copy
	}
}
