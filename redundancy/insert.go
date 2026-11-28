package redundancy

import (
	"time"

	"smpte2022-7/rtp"
)

// Insert parses a raw RTP datagram from the given path and merges it.
// Parse failures are returned to the caller and never enter the buffer, so a
// malformed datagram on one path cannot poison the merge.
func (b *Buffer) Insert(path Path, raw []byte) error {
	pkt, err := rtp.Parse(raw)
	if err != nil {
		return err
	}
	b.InsertPacket(path, pkt)
	return nil
}

// InsertPacket merges an already-parsed RTP packet. The packet must remain
// valid until the resulting outcome has been released from the buffer; the
// buffer does not deep-copy packet contents.
func (b *Buffer) InsertPacket(path Path, pkt *rtp.Packet) {
	if pkt == nil || path > PathB {
		return
	}
	now := b.cfg.Now()

	b.mu.Lock()
	s, evicted := b.getOrCreateStream(pkt.SSRC, now)
	if s == nil {
		// The SSRC bound evicted another stream; register the fresh stream.
		s = b.newStream(pkt.SSRC)
		b.streams[pkt.SSRC] = s
		b.ssrcOrder = append(b.ssrcOrder, pkt.SSRC)
	}

	delta := forwardDiff(pkt.SequenceNumber, s.base)
	var pending []Outcome

	if s.n == 0 {
		// Empty ring: anchor it at the incoming sequence number.
		s.base = pkt.SequenceNumber
		delta = 0
	} else if delta >= uint32(1<<15) && delta >= uint32(s.n) {
		// Older than every buffered position: the position was already released.
		b.stats.LateDuplicates++
		b.mu.Unlock()
		for _, o := range evicted {
			b.deliver(o)
		}
		return
	}

	if delta >= uint32(len(s.ring)) {
		// The new position does not fit. Release just enough head slots to
		// make room when possible; a gap larger than the ring rebuilds it.
		drop := int(delta) - len(s.ring) + 1
		if drop >= s.n {
			pending = append(pending, b.flushLocked(s, s.n, now)...)
			b.stats.OverflowFlushes += uint64(s.n)
			s.base = pkt.SequenceNumber
			delta = 0
		} else {
			pending = append(pending, b.flushLocked(s, drop, now)...)
			b.stats.OverflowFlushes += uint64(drop)
			delta = forwardDiff(pkt.SequenceNumber, s.base)
		}
	}

	if delta >= uint32(s.n) {
		// Extend the occupied region up to the new position.
		s.n = int(delta) + 1
	}
	sl := &s.ring[delta]
	sl.deadline = now.Add(b.cfg.Timeout)

	if sl.filled[path] {
		// Same path retransmitted the same sequence number: not a 2022-7
		// redundancy event, count it and keep the first copy.
		b.stats.LateDuplicates++
	} else {
		sl.filled[path] = true
		sl.packets[path] = pkt
		b.stats.Accepted++

		if sl.filled[PathA] && sl.filled[PathB] {
			if rtp.EqualContent(sl.packets[PathA], sl.packets[PathB]) {
				b.stats.Hits++
			} else {
				b.stats.Conflicts++
			}
		}
	}

	// Release outcomes without holding the lock so a slow consumer cannot
	// block other producers inside the critical section. Evicted stream
	// contents are emitted before the current insert's overflow outcomes.
	b.mu.Unlock()
	for _, o := range evicted {
		b.deliver(o)
	}
	for _, o := range pending {
		b.deliver(o)
	}
}

// getOrCreateStream returns the SSRC's stream, creating it if absent. When the
// SSRC bound is exceeded the oldest stream is evicted first and its pending
// outcomes are returned; in that case the returned stream is nil and the
// caller inserts a fresh one.
func (b *Buffer) getOrCreateStream(ssrc uint32, now time.Time) (*stream, []Outcome) {
	if s, ok := b.streams[ssrc]; ok {
		return s, nil
	}
	if len(b.streams) >= b.cfg.MaxSSRCs {
		return nil, b.evictOldestStream(now)
	}
	s := b.newStream(ssrc)
	b.streams[ssrc] = s
	b.ssrcOrder = append(b.ssrcOrder, ssrc)
	return s, nil
}

func (b *Buffer) newStream(ssrc uint32) *stream {
	return &stream{
		ssrc: ssrc,
		ring: make([]slot, b.cfg.PerSSRCWindow),
	}
}

// evictOldestStream releases the whole stream whose head sequence position is
// oldest in first-appearance order. Its outcomes are returned, not dropped
// silently; the caller emits them outside the lock.
func (b *Buffer) evictOldestStream(now time.Time) []Outcome {
	for idx, ssrc := range b.ssrcOrder {
		s, ok := b.streams[ssrc]
		if !ok {
			continue
		}
		pending := b.flushLocked(s, s.n, now)
		delete(b.streams, ssrc)
		b.ssrcOrder = append(b.ssrcOrder[:idx], b.ssrcOrder[idx+1:]...)
		b.stats.SSRCFlushes++
		return pending
	}
	return nil
}

// flushLocked releases the first count slots of the stream, shifts the ring
// left and advances base. Must be called with b.mu held.
func (b *Buffer) flushLocked(s *stream, count int, now time.Time) []Outcome {
	if count <= 0 {
		return nil
	}
	if count > s.n {
		count = s.n
	}
	out := make([]Outcome, 0, count)
	for i := 0; i < count; i++ {
		if o, ok := b.buildOutcome(&s.ring[i]); ok {
			out = append(out, o)
		}
	}
	remain := s.n - count
	copy(s.ring, s.ring[count:s.n])
	for i := remain; i < s.n; i++ {
		s.ring[i] = slot{}
	}
	s.n = remain
	s.base = uint16(int(s.base) + count)
	return out
}

// buildOutcome turns a slot into a merge outcome. Empty slots (pure sequence
// gaps) yield ok=false and produce nothing.
func (b *Buffer) buildOutcome(sl *slot) (Outcome, bool) {
	a, b2 := sl.filled[PathA], sl.filled[PathB]
	switch {
	case a && b2:
		if rtp.EqualContent(sl.packets[PathA], sl.packets[PathB]) {
			return Outcome{
				Class:        OutcomeHit,
				Packet:       sl.packets[PathA],
				ReceivedPath: PathA,
				AltPath:      PathB,
			}, true
		}
		return Outcome{
			Class:        OutcomeConflict,
			Packet:       sl.packets[PathA],
			Alt:          sl.packets[PathB],
			ReceivedPath: PathA,
			AltPath:      PathB,
		}, true
	case a:
		b.stats.Complements++
		return Outcome{
			Class:        OutcomeComplement,
			Packet:       sl.packets[PathA],
			ReceivedPath: PathA,
		}, true
	case b2:
		b.stats.Complements++
		return Outcome{
			Class:        OutcomeComplement,
			Packet:       sl.packets[PathB],
			ReceivedPath: PathB,
		}, true
	default:
		return Outcome{}, false
	}
}

// deliver sends an outcome, honoring Close.
func (b *Buffer) deliver(o Outcome) {
	select {
	case b.out <- o:
	case <-b.stopCh:
	}
}

// forwardDiff returns (target-base) modulo 2^16 in [0, 65535]. Values below
// 2^15 are treated as forward sequence progress per RFC 3550.
func forwardDiff(target, base uint16) uint32 {
	return uint32(uint16(target - base))
}
