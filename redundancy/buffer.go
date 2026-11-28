// Package redundancy implements SMPTE ST 2022-7 style hitless merge of two
// redundant RTP reception paths.
//
// Packets are deduplicated by SSRC and RTP sequence number. For each sequence
// position the buffer keeps at most one packet per path:
//
//   - a second, content-identical copy is an HIT (redundancy working);
//   - only one path delivered the position, which is still emitted, is a
//     COMPLEMENT (the other path covered a loss);
//   - two copies with differing RTP content are a CONFLICT and are both
//     reported so the caller can alarm/log without silently picking one.
//
// Buffers are strictly bounded: per-SSRC ring capacity plus a maximum number
// of concurrent SSRCs. Overflow and a configurable timeout window both cause
// the oldest sequence positions to be released.
package redundancy

import (
	"sync"
	"time"

	"smpte2022-7/rtp"
)

// Path identifies one of the two redundant reception paths.
type Path uint8

const (
	// PathA and PathB are the two SMPTE 2022-7 reception paths.
	PathA Path = iota
	PathB
)

func (p Path) String() string {
	switch p {
	case PathA:
		return "A"
	case PathB:
		return "B"
	default:
		return "?"
	}
}

// OutcomeClass describes how a released sequence position was merged.
type OutcomeClass uint8

const (
	// OutcomeHit: both paths delivered identical content. One packet is emitted.
	OutcomeHit OutcomeClass = iota
	// OutcomeComplement: only one path delivered the position.
	OutcomeComplement
	// OutcomeConflict: both paths delivered different content for the position.
	OutcomeConflict
)

func (c OutcomeClass) String() string {
	switch c {
	case OutcomeHit:
		return "hit"
	case OutcomeComplement:
		return "complement"
	case OutcomeConflict:
		return "conflict"
	default:
		return "unknown"
	}
}

// Outcome is one merged sequence position released from the buffer.
//
// For Hit and Complement, Packet is the packet to forward and Alt is nil.
// For Conflict, Packet is the copy from the lower-numbered path (A before B)
// and Alt is the other copy; callers must not assume which copy is "correct".
type Outcome struct {
	Class  OutcomeClass
	Packet *rtp.Packet
	Alt    *rtp.Packet
	// ReceivedPath is the path that delivered Packet (both paths on a hit).
	ReceivedPath Path
	AltPath      Path
}

// Stats holds monotonic counters since buffer creation.
type Stats struct {
	Accepted        uint64
	Hits            uint64
	Complements     uint64
	Conflicts       uint64
	LateDuplicates  uint64 // duplicates whose sequence position had already been released
	TimeoutFlushes  uint64
	OverflowFlushes uint64
	SSRCFlushes     uint64 // whole SSRC streams evicted by the SSRC bound
}

// Config configures a Buffer. Zero values are replaced with defaults.
type Config struct {
	// PerSSRCWindow is the maximum number of in-flight sequence positions per
	// SSRC. The oldest positions are released when it is exceeded.
	PerSSRCWindow int
	// MaxSSRCs bounds the number of concurrent SSRC streams. When exceeded,
	// the SSRC with the oldest head sequence position is released entirely.
	MaxSSRCs int
	// Timeout is the maximum time a position waits for its redundant copy.
	// A zero value disables the background sweeper; positions then leave only
	// via overflow or explicit Flush.
	Timeout time.Duration
	// SweepInterval is how often the background sweeper runs. Defaults to
	// Timeout/4 when zero. Ignored when Timeout is zero.
	SweepInterval time.Duration
	// Now supplies the clock; time.Now is used when nil.
	Now func() time.Time
}

func (c Config) withDefaults() Config {
	if c.PerSSRCWindow <= 0 {
		c.PerSSRCWindow = 64
	}
	if c.MaxSSRCs <= 0 {
		c.MaxSSRCs = 16
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Timeout > 0 && c.SweepInterval <= 0 {
		c.SweepInterval = c.Timeout / 4
		if c.SweepInterval <= 0 {
			c.SweepInterval = time.Millisecond
		}
	}
	return c
}

// slot holds up to one packet per redundant path for a sequence position.
type slot struct {
	packets [2]*rtp.Packet
	// filled[i] is true when packets[i] was received.
	filled [2]bool
	// deadline is when the position is released even if a copy never arrives.
	deadline time.Time
}

// stream is the bounded per-SSRC ring of sequence positions.
type stream struct {
	ssrc uint32
	ring []slot
	// base is the sequence number of ring[0], using RTP modular arithmetic.
	base uint16
	// n is the number of occupied leading slots (0..len(ring)).
	n int
}

// Buffer is a thread-safe, bounded SMPTE 2022-7 merge buffer.
type Buffer struct {
	cfg Config

	mu      sync.Mutex
	streams map[uint32]*stream
	// ssrcOrder supports eviction of the oldest stream (append-only ordering
	// of first appearance; evicted entries are skipped on scan).
	ssrcOrder []uint32
	stats     Stats

	out chan Outcome

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// NewBuffer creates a Buffer. Merged outcomes are delivered on the returned
// channel, which is closed by Close. The channel is unbuffered; provide a
// buffered channel via NewBufferWithOutput if backpressure control is needed.
func NewBuffer(cfg Config) (*Buffer, <-chan Outcome) {
	return NewBufferWithOutput(cfg, nil)
}

// NewBufferWithOutput is NewBuffer with a caller-supplied output channel.
// A nil channel allocates an unbuffered one.
func NewBufferWithOutput(cfg Config, out chan Outcome) (*Buffer, <-chan Outcome) {
	cfg = cfg.withDefaults()
	if out == nil {
		out = make(chan Outcome)
	}
	b := &Buffer{
		cfg:     cfg,
		streams: make(map[uint32]*stream),
		out:     out,
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
	}
	if cfg.Timeout > 0 {
		go b.sweeper()
	} else {
		close(b.doneCh)
	}
	return b, out
}
