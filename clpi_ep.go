package bdav

import "fmt"

func (c *CLPI) parseCPI(data []byte) error {
	if c.CPIAddr == 0 {
		return nil
	}
	body, err := boundedSection(data, int(c.CPIAddr), 4)
	if err != nil {
		return fmt.Errorf("bdav: CLPI CPI: %w", err)
	}
	c.CPIType = body[1] & 0x0f
	if c.CPIType == 0 {
		return nil
	}
	if len(body) < 4 {
		return fmt.Errorf("bdav: CLPI CPI is truncated")
	}
	numStreams := int(body[3])
	br := newBitReader(body)
	if err := br.seekByte(4); err != nil {
		return err
	}
	type streamHeader struct {
		pid, streamType, numCoarse, numFine int
		start                               uint32
	}
	headers := make([]streamHeader, 0, numStreams)
	for i := 0; i < numStreams; i++ {
		pid, err := br.read(16)
		if err != nil {
			return err
		}
		if _, err = br.read(10); err != nil {
			return err
		}
		st, err := br.read(4)
		if err != nil {
			return err
		}
		coarse, err := br.read(16)
		if err != nil {
			return err
		}
		fine, err := br.read(18)
		if err != nil {
			return err
		}
		start, err := br.read(32)
		if err != nil {
			return err
		}
		if coarse > 1_000_000 || fine > 4_000_000 {
			return fmt.Errorf("bdav: unreasonable EP-map counts coarse=%d fine=%d", coarse, fine)
		}
		headers = append(headers, streamHeader{
			pid: int(pid), streamType: int(st),
			numCoarse: int(coarse), numFine: int(fine), start: uint32(start),
		})
	}
	// EP_map_for_one_stream_PID_start_address is relative to the beginning of
	// the EP_map body (CPI offset 6 in the full file, body offset 2).
	for _, h := range headers {
		start := 2 + int(h.start)
		if start < 4 || start > len(body) {
			return fmt.Errorf("bdav: EP-map stream start %d outside CPI section", start)
		}
		ep, err := parseEPStream(body[start:], uint16(h.pid), byte(h.streamType), h.numCoarse, h.numFine)
		if err != nil {
			return err
		}
		c.EPStreams = append(c.EPStreams, ep)
	}
	return nil
}

func parseEPStream(data []byte, pid uint16, streamType byte, numCoarse, numFine int) (EPStream, error) {
	ep := EPStream{PID: pid, StreamType: streamType}
	br := newBitReader(data)
	fineStart, err := br.readBE32()
	if err != nil {
		return ep, fmt.Errorf("bdav: EP-map PID %d: %w", pid, err)
	}
	need := numCoarse*8 + 4 + numFine*4
	if need > len(data) {
		return ep, fmt.Errorf("bdav: EP-map PID %d truncated: need %d bytes, have %d", pid, need, len(data))
	}
	for i := 0; i < numCoarse; i++ {
		ref, err := br.read(18)
		if err != nil {
			return ep, err
		}
		pts, err := br.read(14)
		if err != nil {
			return ep, err
		}
		spn, err := br.read(32)
		if err != nil {
			return ep, err
		}
		ep.Coarse = append(ep.Coarse, EPCoarse{
			RefFineID: int(ref), PTS: uint32(pts), SPN: uint32(spn),
		})
	}
	if int(fineStart) > len(data) || int(fineStart)+numFine*4 > len(data) {
		return ep, fmt.Errorf("bdav: EP-map PID %d fine table offset %d out of range", pid, fineStart)
	}
	if err := br.seekByte(int(fineStart)); err != nil {
		return ep, err
	}
	for i := 0; i < numFine; i++ {
		angle, err := br.read(1)
		if err != nil {
			return ep, err
		}
		endPos, err := br.read(3)
		if err != nil {
			return ep, err
		}
		pts, err := br.read(11)
		if err != nil {
			return ep, err
		}
		spn, err := br.read(17)
		if err != nil {
			return ep, err
		}
		ep.Fine = append(ep.Fine, EPFine{
			AngleChange: angle != 0, IEndPositionOffset: uint8(endPos),
			PTS: uint32(pts), SPN: uint16(spn),
		})
	}
	if err := ep.decodeEntries(); err != nil {
		return ep, err
	}
	return ep, nil
}

func (ep *EPStream) decodeEntries() error {
	if len(ep.Coarse) == 0 {
		if len(ep.Fine) != 0 {
			return fmt.Errorf("bdav: EP-map PID %d has fine entries without coarse entries", ep.PID)
		}
		return nil
	}
	usedFine := make([]bool, len(ep.Fine))
	for ci, coarse := range ep.Coarse {
		if coarse.RefFineID < 0 || coarse.RefFineID >= len(ep.Fine) {
			return fmt.Errorf("bdav: EP-map PID %d coarse %d references fine %d (have %d)", ep.PID, ci, coarse.RefFineID, len(ep.Fine))
		}
		start := coarse.RefFineID
		end := len(ep.Fine)
		if ci+1 < len(ep.Coarse) {
			end = ep.Coarse[ci+1].RefFineID
			if end < start || end > len(ep.Fine) {
				return fmt.Errorf("bdav: EP-map PID %d coarse fine range %d..%d is invalid", ep.PID, start, end)
			}
		}
		basePTS := uint64(coarse.PTS&^1) << 18
		baseSPN := uint64(coarse.SPN &^ 0x1ffff)
		for fi := start; fi < end; fi++ {
			if usedFine[fi] {
				return fmt.Errorf("bdav: EP-map PID %d fine entry %d is referenced more than once", ep.PID, fi)
			}
			usedFine[fi] = true
			fine := ep.Fine[fi]
			ep.Entries = append(ep.Entries, EPEntry{
				Index: len(ep.Entries), FineIndex: fi, CoarseIndex: ci,
				PTS:                MediaTime(basePTS + uint64(fine.PTS)<<8),
				SPN:                uint32(baseSPN + uint64(fine.SPN)),
				AngleChange:        fine.AngleChange,
				IEndPositionOffset: fine.IEndPositionOffset,
			})
		}
	}
	return nil
}

// EPStreamForPID returns the EP-map for pid. It deliberately does not choose a
// fallback stream when pid is absent.
func (c *CLPI) EPStreamForPID(pid uint16) (*EPStream, error) {
	for i := range c.EPStreams {
		if c.EPStreams[i].PID == pid {
			if len(c.EPStreams[i].Entries) == 0 {
				return nil, fmt.Errorf("%w for PID %d", ErrEPMapMissing, pid)
			}
			return &c.EPStreams[i], nil
		}
	}
	return nil, fmt.Errorf("%w for PID %d", ErrEPMapMissing, pid)
}

// PrimaryVideoPID selects a declared video PID from CLPI ProgramInfo. If the
// program map is absent it falls back to the first EP-map stream only when
// there is exactly one stream.
func (c *CLPI) PrimaryVideoPID() (uint16, error) {
	for _, p := range c.Programs {
		for _, s := range p.Streams {
			switch s.CodingType {
			case 0x01, 0x02, 0xea, 0x1b, 0x20, 0x24:
				return s.PID, nil
			}
		}
	}
	if len(c.EPStreams) == 1 {
		return c.EPStreams[0].PID, nil
	}
	return 0, fmt.Errorf("bdav: cannot select primary video PID")
}

// LookupSPN resolves a 45 kHz timestamp to an EP-map source packet number.
// before selects the last entry at or before t; otherwise the first entry at or
// after t. Missing maps and out-of-range targets return errors, never SPN 0.
func (ep *EPStream) LookupSPN(t MediaTime, before bool) (EPEntry, error) {
	if len(ep.Entries) == 0 {
		return EPEntry{}, fmt.Errorf("%w for PID %d", ErrEPMapMissing, ep.PID)
	}
	if before {
		lo, hi := 0, len(ep.Entries)
		for lo < hi {
			mid := (lo + hi) / 2
			if ep.Entries[mid].PTS <= t {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo == 0 {
			return EPEntry{}, fmt.Errorf("%w: %s precedes first EP entry %s", ErrChapterNotIndexed, t, ep.Entries[0].PTS)
		}
		return ep.Entries[lo-1], nil
	}
	lo, hi := 0, len(ep.Entries)
	for lo < hi {
		mid := (lo + hi) / 2
		if ep.Entries[mid].PTS < t {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == len(ep.Entries) {
		return EPEntry{}, fmt.Errorf("%w: %s follows last EP entry %s", ErrChapterNotIndexed, t, ep.Entries[len(ep.Entries)-1].PTS)
	}
	return ep.Entries[lo], nil
}

// LookupAtSPN returns the last EP entry at or before spn.
func (ep *EPStream) LookupAtSPN(spn uint32) (EPEntry, error) {
	if len(ep.Entries) == 0 {
		return EPEntry{}, fmt.Errorf("%w for PID %d", ErrEPMapMissing, ep.PID)
	}
	lo, hi := 0, len(ep.Entries)
	for lo < hi {
		mid := (lo + hi) / 2
		if ep.Entries[mid].SPN <= spn {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return EPEntry{}, fmt.Errorf("%w: SPN %d precedes first EP entry %d", ErrChapterNotIndexed, spn, ep.Entries[0].SPN)
	}
	return ep.Entries[lo-1], nil
}

// DecodeEPTime decodes the 32-bit EP timing value used by fixtures and
// callers that need to construct or inspect raw coarse/fine fields.
func DecodeEPTime(coarse uint32, fine uint32) MediaTime {
	return MediaTime(uint64(coarse&^1)<<18 + uint64(fine)<<8)
}
