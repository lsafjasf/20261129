package psipmap

import (
	"bytes"
	"fmt"
	"io"
)

const (
	tsPacketSize = 188
	psipBasePID  = 0x1FFB
	maxSection   = 4096
)

type rawSection struct {
	Data        []byte
	PID         uint16
	FirstPacket uint64
	LastPacket  uint64
	Repeats     int
}

type capture struct {
	Packets     int
	RawSections []rawSection
	Diagnostics []Diagnostic
}

type sectionAssembler struct {
	buf         []byte
	target      int
	firstPacket uint64
	lastPacket  uint64
	active      bool
}

type demuxer struct {
	assemblers  map[uint16]*sectionAssembler
	records     map[string]*rawSection
	order       []string
	packets     int
	diagnostics []Diagnostic
}

func knownTableID(tableID uint8) bool {
	switch tableID {
	case 0x00, 0x02, 0xC8, 0xC9:
		return true
	default:
		return false
	}
}

func (d *demuxer) diagnose(message string, packet uint64, pid uint16) {
	d.diagnostics = append(d.diagnostics, Diagnostic{
		Severity: SeverityWarning,
		Message:  message,
		Packet:   packet,
		PID:      pid,
	})
}

func (a *sectionAssembler) reset() {
	a.buf = nil
	a.target = 0
	a.firstPacket = 0
	a.lastPacket = 0
	a.active = false
}

func (a *sectionAssembler) updateTarget() error {
	if a.target != 0 || len(a.buf) < 3 {
		return nil
	}
	a.target = 3 + (int(a.buf[1]&0x0F)<<8 | int(a.buf[2]))
	if a.target < 12 || a.target > maxSection {
		return fmt.Errorf("invalid section_length %d", a.target-3)
	}
	return nil
}

func (a *sectionAssembler) feed(data []byte, packet uint64, allowStart bool, pid uint16) ([]rawSection, []Diagnostic) {
	var done []rawSection
	var diags []Diagnostic
	for len(data) > 0 {
		if !a.active {
			if allowStart && stuffingOnly(data) {
				return done, diags
			}
			if !allowStart || !knownTableID(data[0]) {
				return done, diags
			}
			a.active = true
			a.buf = a.buf[:0]
			a.target = 0
			a.firstPacket = packet
		}
		a.lastPacket = packet

		if err := a.updateTarget(); err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				Message:  fmt.Sprintf("discarding malformed PID 0x%04x section: %v", pid, err),
				Packet:   packet,
				PID:      pid,
			})
			a.reset()
			return done, diags
		}

		need := 1
		if a.target != 0 {
			need = a.target - len(a.buf)
		}
		if need > len(data) {
			need = len(data)
		}
		a.buf = append(a.buf, data[:need]...)
		data = data[need:]

		if a.target != 0 && len(a.buf) == a.target {
			done = append(done, rawSection{
				Data:        append([]byte(nil), a.buf...),
				PID:         pid,
				FirstPacket: a.firstPacket,
				LastPacket:  a.lastPacket,
				Repeats:     1,
			})
			a.reset()
			allowStart = true
		}
	}
	return done, diags
}

func stuffingOnly(data []byte) bool {
	for _, value := range data {
		if value != 0x00 && value != 0xFF {
			return false
		}
	}
	return true
}

func (d *demuxer) record(sections []rawSection) {
	for _, sec := range sections {
		key := fmt.Sprintf("%04x:%s", sec.PID, string(sec.Data))
		if existing, ok := d.records[key]; ok {
			existing.LastPacket = sec.LastPacket
			existing.Repeats++
			continue
		}
		copySection := sec
		d.records[key] = &copySection
		d.order = append(d.order, key)
	}
}

func (d *demuxer) feedPacket(packetData []byte, packet uint64) {
	if len(packetData) < tsPacketSize || packetData[0] != 0x47 {
		d.diagnose("invalid transport packet or sync byte", packet, 0)
		return
	}
	pid := uint16(packetData[1]&0x1F)<<8 | uint16(packetData[2])
	pusi := packetData[1]&0x40 != 0
	scrambling := packetData[3] >> 6
	adaptationControl := (packetData[3] >> 4) & 0x03
	if scrambling != 0 {
		d.diagnose("scrambled transport packet ignored", packet, pid)
		return
	}
	if adaptationControl == 0 {
		d.diagnose("reserved adaptation_field_control ignored", packet, pid)
		return
	}

	offset := 4
	if adaptationControl&0x02 != 0 {
		adaptationLength := int(packetData[4])
		if 5+adaptationLength > tsPacketSize {
			d.diagnose("adaptation field exceeds packet", packet, pid)
			return
		}
		offset = 5 + adaptationLength
	}
	if adaptationControl&0x01 == 0 || offset >= tsPacketSize {
		return
	}
	payload := packetData[offset:]

	asm, ok := d.assemblers[pid]
	if !ok {
		asm = &sectionAssembler{}
		d.assemblers[pid] = asm
	}

	if !pusi {
		sections, diags := asm.feed(payload, packet, false, pid)
		d.record(sections)
		d.diagnostics = append(d.diagnostics, diags...)
		return
	}

	pointer := int(payload[0])
	if 1+pointer > len(payload) {
		d.diagnose("pointer_field exceeds payload", packet, pid)
		asm.reset()
		return
	}
	prefix := payload[1 : 1+pointer]
	if len(prefix) > 0 && asm.active {
		sections, diags := asm.feed(prefix, packet, false, pid)
		d.record(sections)
		d.diagnostics = append(d.diagnostics, diags...)
	}
	if asm.active {
		d.diagnose("unfinished section discarded at a new payload unit", packet, pid)
		asm.reset()
	}
	rest := payload[1+pointer:]
	if len(rest) == 0 {
		return
	}
	sections, diags := asm.feed(rest, packet, true, pid)
	d.record(sections)
	d.diagnostics = append(d.diagnostics, diags...)
}

func detectTSLayout(data []byte) (stride, firstSync int, err error) {
	candidates := []int{188, 192, 204, 208}
	limit := len(data)
	if limit > 4096 {
		limit = 4096
	}
	for _, candidate := range candidates {
		for start := 0; start < candidate && start < limit; start++ {
			if data[start] != 0x47 {
				continue
			}
			count := 0
			for count < 5 {
				index := start + count*candidate
				if index >= len(data) || data[index] != 0x47 {
					break
				}
				count++
			}
			required := 3
			if start+2*candidate >= len(data) {
				required = 2
			}
			if count >= required {
				return candidate, start, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("cannot find an MPEG-TS sync pattern (188/192/204/208 byte strides)")
}

func demuxTransportStream(data []byte) (*capture, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty transport stream")
	}
	stride, firstSync, err := detectTSLayout(data)
	if err != nil {
		return nil, err
	}
	d := &demuxer{
		assemblers: make(map[uint16]*sectionAssembler),
		records:    make(map[string]*rawSection),
	}
	packetIndex := uint64(0)
	for pos := firstSync; pos+tsPacketSize <= len(data); pos += stride {
		packetIndex++
		d.packets++
		d.feedPacket(data[pos:pos+tsPacketSize], packetIndex)
	}
	if packetIndex == 0 {
		return nil, fmt.Errorf("no complete transport packets")
	}

	out := &capture{
		Packets:     d.packets,
		Diagnostics: append([]Diagnostic(nil), d.diagnostics...),
	}
	for _, key := range d.order {
		out.RawSections = append(out.RawSections, *d.records[key])
	}
	return out, nil
}

// AnalyzeTransportStream reads an MPEG-TS stream and builds the current
// program/source/audio-language graph together with version conflicts.
func AnalyzeTransportStream(r io.Reader, opts Options) (*Report, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return AnalyzeTransportStreamBytes(data, opts)
}

// AnalyzeTransportStreamBytes is the []byte variant of AnalyzeTransportStream.
func AnalyzeTransportStreamBytes(data []byte, opts Options) (*Report, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("empty transport stream")
	}
	cap, err := demuxTransportStream(data)
	if err != nil {
		return nil, err
	}
	return analyzeCapture(cap, opts)
}

// Analyze is a short alias for AnalyzeTransportStreamBytes.
func Analyze(data []byte, opts Options) (*Report, error) {
	return AnalyzeTransportStreamBytes(data, opts)
}
