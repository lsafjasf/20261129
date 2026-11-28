package redundancy

import (
	"sync"
	"testing"
	"time"
)

func TestConcurrentMergeAndBound(t *testing.T) {
	const (
		window  = 8
		maxSSRC = 2
		total   = 500
	)
	out := make(chan Outcome, 64)
	b, ch := NewBufferWithOutput(Config{
		PerSSRCWindow: window,
		MaxSSRCs:      maxSSRC,
		Timeout:       time.Millisecond,
		SweepInterval: time.Millisecond,
	}, out)

	var wg sync.WaitGroup
	for _, path := range []Path{PathA, PathB} {
		wg.Add(1)
		go func(p Path) {
			defer wg.Done()
			for seq := 0; seq < total; seq++ {
				b.InsertPacket(p, pkt(42, uint16(seq), uint32(seq), "payload"))
			}
		}(path)
	}

	seen := make(map[uint16]int)
	done := make(chan struct{})
	go func() {
		for o := range ch {
			seen[o.Packet.SequenceNumber]++
		}
		close(done)
	}()

	wg.Wait()
	b.Flush()
	b.Close()
	close(out)
	<-done

	if len(seen) != total {
		t.Fatalf("expected %d unique sequences, got %d", total, len(seen))
	}
	for seq, count := range seen {
		if count != 1 {
			t.Fatalf("seq %d emitted %d times, want exactly 1", seq, count)
		}
	}

	stats := b.Stats()
	if stats.Conflicts != 0 {
		t.Fatalf("identical streams must not conflict: %+v", stats)
	}
	if stats.Hits+stats.Complements != total {
		t.Fatalf("every position must be hit or complement: %+v", stats)
	}

	// Invariant: at no point may a stream hold more than window positions,
	// nor the buffer more than maxSSRC streams.
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.streams) > maxSSRC {
		t.Fatalf("SSRC bound violated: %d", len(b.streams))
	}
	for _, s := range b.streams {
		if s.n > window {
			t.Fatalf("window bound violated for ssrc %d: %d", s.ssrc, s.n)
		}
	}
}

func TestRawInsertRejectsGarbage(t *testing.T) {
	b, ch, _ := newTestBuffer(t, Config{PerSSRCWindow: 4, MaxSSRCs: 1}, 8)
	defer b.Close()

	if err := b.Insert(PathA, []byte{0x00, 0x01}); err == nil {
		t.Fatal("malformed datagram must return a parse error")
	}
	if got := drain(ch); len(got) != 0 {
		t.Fatalf("malformed datagram must not enter the buffer: %+v", got)
	}
}
