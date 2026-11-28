package redundancy

import (
	"testing"
	"time"

	"smpte2022-7/rtp"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestBuffer(t *testing.T, cfg Config, outCap int) (*Buffer, <-chan Outcome, *fakeClock) {
	t.Helper()
	clock := &fakeClock{t: time.Unix(1000, 0)}
	cfg.Now = clock.now
	out := make(chan Outcome, outCap)
	b, ch := NewBufferWithOutput(cfg, out)
	return b, ch, clock
}

func pkt(ssrc uint32, seq uint16, ts uint32, payload string) *rtp.Packet {
	p, err := rtp.Parse(buildTestPacket(ssrc, seq, ts, []byte(payload)))
	if err != nil {
		panic(err)
	}
	return p
}

// buildTestPacket mirrors the helper in the rtp package without exporting it.
func buildTestPacket(ssrc uint32, seq uint16, ts uint32, payload []byte) []byte {
	buf := make([]byte, 12+len(payload))
	buf[0] = 0x80
	buf[1] = 96
	buf[2] = byte(seq >> 8)
	buf[3] = byte(seq)
	buf[4] = byte(ts >> 24)
	buf[5] = byte(ts >> 16)
	buf[6] = byte(ts >> 8)
	buf[7] = byte(ts)
	buf[8] = byte(ssrc >> 24)
	buf[9] = byte(ssrc >> 16)
	buf[10] = byte(ssrc >> 8)
	buf[11] = byte(ssrc)
	copy(buf[12:], payload)
	return buf
}

func drain(ch <-chan Outcome) []Outcome {
	var out []Outcome
	for {
		select {
		case o := <-ch:
			out = append(out, o)
		default:
			return out
		}
	}
}

func TestHitAndComplement(t *testing.T) {
	b, ch, clock := newTestBuffer(t, Config{PerSSRCWindow: 4, MaxSSRCs: 2, Timeout: 10 * time.Millisecond}, 16)
	defer b.Close()

	b.InsertPacket(PathA, pkt(1, 0, 100, "p0"))
	b.InsertPacket(PathB, pkt(1, 0, 100, "p0")) // identical: hit
	b.InsertPacket(PathA, pkt(1, 1, 101, "p1")) // path B missing: complement

	b.Flush()
	got := drain(ch)
	if len(got) != 2 {
		t.Fatalf("expected 2 outcomes, got %d: %+v", len(got), got)
	}
	if got[0].Class != OutcomeHit || got[0].ReceivedPath != PathA || got[0].AltPath != PathB {
		t.Fatalf("seq0 should be a hit: %+v", got[0])
	}
	if got[1].Class != OutcomeComplement || got[1].ReceivedPath != PathA {
		t.Fatalf("seq1 should be complement from A: %+v", got[1])
	}

	stats := b.Stats()
	if stats.Hits != 1 || stats.Complements != 1 || stats.Accepted != 3 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	_ = clock
}

func TestConflictSameTimestampDifferentPayload(t *testing.T) {
	b, ch, _ := newTestBuffer(t, Config{PerSSRCWindow: 4, MaxSSRCs: 2}, 16)
	defer b.Close()

	b.InsertPacket(PathA, pkt(9, 5, 777, "alpha"))
	b.InsertPacket(PathB, pkt(9, 5, 777, "beta")) // same ts, different payload
	b.Flush()

	got := drain(ch)
	if len(got) != 1 || got[0].Class != OutcomeConflict {
		t.Fatalf("expected one conflict, got %+v", got)
	}
	if string(got[0].Packet.Payload) != "alpha" || string(got[0].Alt.Payload) != "beta" {
		t.Fatalf("conflict must retain both copies: %+v", got[0])
	}
	if b.Stats().Conflicts != 1 {
		t.Fatalf("conflict counter: %+v", b.Stats())
	}
}

func TestTimeoutWindow(t *testing.T) {
	b, ch, clock := newTestBuffer(t, Config{
		PerSSRCWindow: 4,
		MaxSSRCs:      2,
		Timeout:       10 * time.Millisecond,
	}, 16)
	defer b.Close()

	b.InsertPacket(PathA, pkt(1, 0, 1, "a"))
	if got := drain(ch); len(got) != 0 {
		t.Fatalf("nothing should leave before timeout: %+v", got)
	}

	clock.advance(11 * time.Millisecond)
	b.sweep()

	got := drain(ch)
	if len(got) != 1 || got[0].Class != OutcomeComplement {
		t.Fatalf("timeout should release complement, got %+v", got)
	}
	if b.Stats().TimeoutFlushes != 1 {
		t.Fatalf("timeout counter: %+v", b.Stats())
	}
}

func TestBoundedOverflow(t *testing.T) {
	b, ch, _ := newTestBuffer(t, Config{PerSSRCWindow: 3, MaxSSRCs: 2}, 32)
	defer b.Close()

	for seq := uint16(0); seq < 5; seq++ {
		b.InsertPacket(PathA, pkt(1, seq, uint32(seq), "x"))
	}
	got := drain(ch)
	// Window of 3 with seq 0..4: seq 0 leaves on seq 3, then seq 1 on seq 4.
	if len(got) != 2 {
		t.Fatalf("overflow should release 2 positions, got %d", len(got))
	}
	if got[0].Packet.SequenceNumber != 0 || got[1].Packet.SequenceNumber != 1 {
		t.Fatalf("overflow order wrong: %d %d", got[0].Packet.SequenceNumber, got[1].Packet.SequenceNumber)
	}
	if b.Stats().OverflowFlushes != 2 {
		t.Fatalf("overflow counter: %+v", b.Stats())
	}

	b.Flush()
	rest := drain(ch)
	if len(rest) != 3 {
		t.Fatalf("remaining positions: %d", len(rest))
	}
}

func TestSSRCBoundEvictsOldest(t *testing.T) {
	b, ch, _ := newTestBuffer(t, Config{PerSSRCWindow: 4, MaxSSRCs: 2}, 32)
	defer b.Close()

	b.InsertPacket(PathA, pkt(100, 0, 0, "s100"))
	b.InsertPacket(PathA, pkt(200, 0, 0, "s200"))
	b.InsertPacket(PathA, pkt(300, 0, 0, "s300")) // forces eviction of SSRC 100

	got := drain(ch)
	if len(got) != 1 || got[0].Packet.SSRC != 100 {
		t.Fatalf("oldest SSRC should be evicted first: %+v", got)
	}
	if b.Stats().SSRCFlushes != 1 {
		t.Fatalf("ssrc counter: %+v", b.Stats())
	}
}

func TestLateDuplicateAfterRelease(t *testing.T) {
	b, ch, _ := newTestBuffer(t, Config{PerSSRCWindow: 2, MaxSSRCs: 2}, 32)
	defer b.Close()

	b.InsertPacket(PathA, pkt(1, 0, 0, "a"))
	b.InsertPacket(PathA, pkt(1, 1, 0, "b"))
	b.InsertPacket(PathA, pkt(1, 2, 0, "c")) // pushes seq 0 out (window of 2)
	b.InsertPacket(PathB, pkt(1, 0, 0, "a")) // too late: seq 0 already gone

	if got := drain(ch); len(got) != 1 || got[0].Packet.SequenceNumber != 0 {
		t.Fatalf("only overflow outcome expected, got %d", len(got))
	}
	if b.Stats().LateDuplicates != 1 {
		t.Fatalf("late duplicate counter: %+v", b.Stats())
	}
}

func TestSequenceRollover(t *testing.T) {
	b, ch, _ := newTestBuffer(t, Config{PerSSRCWindow: 4, MaxSSRCs: 1}, 32)
	defer b.Close()

	b.InsertPacket(PathA, pkt(1, 0xfffe, 1, "a"))
	b.InsertPacket(PathB, pkt(1, 0xffff, 2, "b"))
	b.InsertPacket(PathA, pkt(1, 0x0000, 3, "c"))
	b.InsertPacket(PathB, pkt(1, 0x0001, 4, "d"))
	b.Flush()

	got := drain(ch)
	if len(got) != 4 {
		t.Fatalf("expected 4 outcomes across rollover, got %d", len(got))
	}
	want := []uint16{0xfffe, 0xffff, 0x0000, 0x0001}
	for i, w := range want {
		if got[i].Packet.SequenceNumber != w {
			t.Fatalf("position %d: want seq %d, got %d", i, w, got[i].Packet.SequenceNumber)
		}
	}
}
