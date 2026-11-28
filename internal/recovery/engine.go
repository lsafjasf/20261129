package recovery

import (
	"sort"

	"ristrecovery/internal/seq"
)

// gap tracks one missing sequence number between two received packets.
type gap struct {
	sequence   uint16
	detectedAt int64
	nackAt     int64
	expired    bool
}

type session struct {
	name    string
	ssrc    uint32
	seen    bool
	maxSeq  uint16
	gaps    map[uint16]*gap
	records []Record
	stats   Stats
}

// Engine is a stateful receiver reconstruction pass over one capture.
type Engine struct {
	playoutUsec int64
	sessions    map[uint32]*session
}

// NewEngine builds an engine with the given playout (loss detection)
// window. A gap is declared unavailable once it stays open longer than
// playoutUsec after it was first detected.
func NewEngine(playoutUsec int64) *Engine {
	return &Engine{
		playoutUsec: playoutUsec,
		sessions:    make(map[uint32]*session),
	}
}

func (e *Engine) get(ssrc uint32) *session {
	s, ok := e.sessions[ssrc]
	if !ok {
		s = &session{
			name: sessionName(ssrc),
			ssrc: ssrc,
			gaps: make(map[uint16]*gap),
		}
		s.stats.Session = s.name
		s.stats.SSRC = ssrc
		e.sessions[ssrc] = s
	}
	return s
}

// HandleNACK records a retransmission request for every listed PID.
func (e *Engine) HandleNACK(ssrc uint32, tsUsec int64, pids []uint16) {
	s := e.get(ssrc)
	for _, pid := range pids {
		s.stats.NACKs++
		if g, ok := s.gaps[pid]; ok && !g.expired {
			if g.nackAt == 0 {
				g.nackAt = tsUsec
			}
		}
	}
}

// HandleRTP processes one observed media packet in arrival order.
func (e *Engine) HandleRTP(ssrc uint32, sequence uint16, retrans bool, tsUsec int64) Record {
	e.expireGaps(ssrc, tsUsec)
	s := e.get(ssrc)

	rec := Record{
		Session:     s.name,
		SSRC:        ssrc,
		Sequence:    sequence,
		ArrivalUsec: tsUsec,
		RetransBit:  retrans,
	}

	if !s.seen {
		s.seen = true
		s.maxSeq = sequence
		rec.Disposition = OriginalInOrder
		rec.Outcome = OutcomeNone
		return e.commit(s, rec)
	}

	if g, ok := s.gaps[sequence]; ok {
		rec.GapDetectedAt = g.detectedAt
		rec.NackArrival = g.nackAt
		if g.expired {
			rec.Disposition = LateDuplicate
			rec.Outcome = OutcomeDiscarded
			return e.commit(s, rec)
		}
		g.expired = true // gap is now resolved; block later duplicate copies
		if retrans {
			rec.Disposition = RetransRecovered
			rec.Outcome = OutcomeRetrans
		} else {
			rec.Disposition = LateOriginal
			rec.Outcome = OutcomeLate
		}
		rec.RecoveredAt = tsUsec
		rec.RecoveredUsec = tsUsec - g.detectedAt
		return e.commit(s, rec)
	}

	// Already present sequence with no open gap: a redundant duplicate.
	if !seq.Ahead(sequence, s.maxSeq) {
		rec.Disposition = Duplicate
		rec.Outcome = OutcomeDup
		return e.commit(s, rec)
	}

	// New high sequence: materialize everything it skipped as gaps.
	for distance := seq.Diff(sequence, s.maxSeq); distance > 1; distance-- {
		missing := seq.Add(s.maxSeq, distance-1)
		if _, ok := s.gaps[missing]; !ok {
			s.gaps[missing] = &gap{sequence: missing, detectedAt: tsUsec}
		}
	}
	s.maxSeq = sequence
	rec.Disposition = OriginalInOrder
	rec.Outcome = OutcomeNone
	return e.commit(s, rec)
}

func (e *Engine) commit(s *session, rec Record) Record {
	s.stats.observe(rec)
	s.records = append(s.records, rec)
	return rec
}

// expireGaps marks open gaps whose playout deadline has passed.
func (e *Engine) expireGaps(ssrc uint32, now int64) {
	s, ok := e.sessions[ssrc]
	if !ok {
		return
	}
	seqs := make([]uint16, 0, len(s.gaps))
	for sequence := range s.gaps {
		seqs = append(seqs, sequence)
	}
	sort.Slice(seqs, func(i, j int) bool { return seq.Diff(seqs[i], seqs[j]) < 0 })
	for _, sequence := range seqs {
		g := s.gaps[sequence]
		if !g.expired && now-g.detectedAt >= e.playoutUsec {
			g.expired = true
			rec := Record{
				Session:       s.name,
				SSRC:          ssrc,
				Sequence:      sequence,
				ArrivalUsec:   g.detectedAt + e.playoutUsec,
				Disposition:   Unavailable,
				Outcome:       OutcomeLost,
				NackArrival:   g.nackAt,
				GapDetectedAt: g.detectedAt,
			}
			s.stats.observe(rec)
			s.records = append(s.records, rec)
		}
	}
}

// Flush marks every still-open gap as unavailable at the end of capture.
func (e *Engine) Flush() {
	for ssrc, s := range e.sessions {
		e.expireGaps(ssrc, maxInt64(s.records))
		seqs := make([]uint16, 0, len(s.gaps))
		for sequence := range s.gaps {
			seqs = append(seqs, sequence)
		}
		sort.Slice(seqs, func(i, j int) bool { return seq.Diff(seqs[i], seqs[j]) < 0 })
		for _, sequence := range seqs {
			g := s.gaps[sequence]
			if !g.expired {
				g.expired = true
				rec := Record{
					Session:       s.name,
					SSRC:          ssrc,
					Sequence:      g.sequence,
					ArrivalUsec:   maxInt64(s.records),
					Disposition:   Unavailable,
					Outcome:       OutcomeLost,
					NackArrival:   g.nackAt,
					GapDetectedAt: g.detectedAt,
				}
				s.stats.observe(rec)
				s.records = append(s.records, rec)
			}
		}
	}
}

// Records returns the recovery path sorted by session, sequence and the
// time the row was observed (detection/deadline/arrival).
func (e *Engine) Records() []Record {
	var out []Record
	for _, s := range e.sessions {
		out = append(out, s.records...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Session != out[j].Session {
			return out[i].Session < out[j].Session
		}
		if d := seq.Diff(out[i].Sequence, out[j].Sequence); d != 0 {
			return d < 0
		}
		return out[i].ArrivalUsec < out[j].ArrivalUsec
	})
	return out
}

// Stats returns per-session counters ordered by session name.
func (e *Engine) Stats() []Stats {
	out := make([]Stats, 0, len(e.sessions))
	for _, s := range e.sessions {
		out = append(out, s.stats)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Session < out[j].Session })
	return out
}

func maxInt64(records []Record) int64 {
	var max int64
	for _, r := range records {
		if r.ArrivalUsec > max {
			max = r.ArrivalUsec
		}
	}
	return max
}

func sessionName(ssrc uint32) string {
	switch ssrc {
	case 0xA1100001:
		return "A"
	case 0xB2200002:
		return "B"
	}
	return "SSRC-" + hexSSRC(ssrc)
}
