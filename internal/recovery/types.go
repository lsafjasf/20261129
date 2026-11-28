// Package recovery reconstructs the receiver-side recovery path of RIST
// sessions from a timestamped capture. It keeps duplicate packets, late
// originals and successful retransmissions as distinct dispositions
// instead of lumping them into one "recovered" counter.
package recovery

// Disposition is the role of one observed packet relative to the stream.
type Disposition string

const (
	// OriginalInOrder is the first usable copy, received in sequence.
	OriginalInOrder Disposition = "original_in_order"
	// Duplicate is a repeat copy of a sequence already held in the buffer.
	Duplicate Disposition = "duplicate"
	// RetransRecovered fills an open gap using a packet with the RIST
	// retransmission bit set, before the playout deadline.
	RetransRecovered Disposition = "retrans_recovered"
	// LateOriginal fills an open gap from a non-retransmission copy
	// that arrived after the gap was first detected, before the deadline.
	LateOriginal Disposition = "late_original"
	// Unavailable is a gap whose playout deadline expired without data.
	Unavailable Disposition = "unavailable"
	// LateDuplicate is any copy arriving after the gap already expired;
	// it cannot restore the missing sequence and is not a recovery.
	LateDuplicate Disposition = "late_duplicate"
)

// Outcome reduces dispositions to the mutually exclusive recovery classes.
type Outcome string

const (
	OutcomeNone    Outcome = "none"
	OutcomeRetrans Outcome = "retransmit"
	OutcomeLate    Outcome = "late_original"
	OutcomeDup     Outcome = "duplicate"
	OutcomeLost    Outcome = "unavailable"
	// OutcomeDiscarded is a copy arriving after its gap was already
	// resolved or expired; it changes nothing and is not a recovery.
	OutcomeDiscarded Outcome = "discarded"
)

// Record is one row of the reconstructed recovery path.
type Record struct {
	Session       string
	SSRC          uint32
	Sequence      uint16
	ArrivalUsec   int64
	Disposition   Disposition
	Outcome       Outcome
	RetransBit    bool
	NackArrival   int64
	GapDetectedAt int64
	RecoveredAt   int64
	RecoveredUsec int64
}

// Stats are the corrected per-session counters.
type Stats struct {
	Session          string
	SSRC             uint32
	OriginalInOrder  int
	Duplicates       int
	LateDuplicates   int
	RetransRecovered int
	LateOriginal     int
	Unavailable      int
	NACKs            int
	// LegacyRecovered is the old, conflated accounting: every copy that
	// was once "missing or repeated" counted as a single recovery.
	LegacyRecovered int
}

func (s *Stats) observe(r Record) {
	switch r.Disposition {
	case OriginalInOrder:
		s.OriginalInOrder++
	case Duplicate:
		s.Duplicates++
		s.LegacyRecovered++
	case LateDuplicate:
		s.LateDuplicates++
	case RetransRecovered:
		s.RetransRecovered++
		s.LegacyRecovered++
	case LateOriginal:
		s.LateOriginal++
		s.LegacyRecovered++
	case Unavailable:
		s.Unavailable++
	}
}
