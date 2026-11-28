package recovery

import "testing"

const ssrc = 4242

func feed(e *Engine, sequence uint16, retrans bool, ts int64) Disposition {
	return e.HandleRTP(ssrc, sequence, retrans, ts).Disposition
}

func TestDispositions(t *testing.T) {
	e := NewEngine(100)

	if d := feed(e, 10, false, 0); d != OriginalInOrder {
		t.Fatalf("first = %s", d)
	}
	if d := feed(e, 10, false, 5); d != Duplicate {
		t.Fatalf("repeat = %s", d)
	}

	// 11 missing: jump ahead opens a gap, then a retransmit fills it.
	if d := feed(e, 12, false, 10); d != OriginalInOrder {
		t.Fatalf("gap opener = %s", d)
	}
	e.HandleNACK(ssrc, 12, []uint16{11})
	if d := feed(e, 11, true, 40); d != RetransRecovered {
		t.Fatalf("retrans = %s", d)
	}
	// The original shows up late after recovery: discarded, not another recovery.
	if d := feed(e, 11, false, 60); d != LateDuplicate {
		t.Fatalf("post-recovery copy = %s", d)
	}

	// 13 missing and expires before any data arrives.
	if d := feed(e, 14, false, 70); d != OriginalInOrder {
		t.Fatalf("second gap opener = %s", d)
	}
	// A late original (no retrans bit) beats the deadline for gap 15.
	if d := feed(e, 16, false, 80); d != OriginalInOrder {
		t.Fatalf("third gap opener = %s", d)
	}
	if d := feed(e, 15, false, 90); d != LateOriginal {
		t.Fatalf("late original = %s", d)
	}

	// Tick past the 100us playout window for gap 13 (detected at 70).
	if d := feed(e, 17, false, 200); d != OriginalInOrder {
		t.Fatalf("after deadline = %s", d)
	}
	e.Flush()

	stats := e.Stats()[0]
	want := map[string]int{
		"orig":   stats.OriginalInOrder,
		"dup":    stats.Duplicates,
		"ldup":   stats.LateDuplicates,
		"retr":   stats.RetransRecovered,
		"late":   stats.LateOriginal,
		"unav":   stats.Unavailable,
		"nack":   stats.NACKs,
		"legacy": stats.LegacyRecovered,
	}
	expect := map[string]int{
		"orig": 5, "dup": 1, "ldup": 1, "retr": 1,
		"late": 1, "unav": 1, "nack": 1, "legacy": 3,
	}
	for k, v := range expect {
		if want[k] != v {
			t.Errorf("%s = %d, want %d", k, want[k], v)
		}
	}
}

func TestWrapRecovery(t *testing.T) {
	e := NewEngine(100)
	feed(e, 65534, false, 0)
	feed(e, 65535, false, 10)
	// 0 is next after 65535; 1 arrives first, opening gap 0 across the wrap.
	feed(e, 1, false, 20)
	if d := feed(e, 0, true, 50); d != RetransRecovered {
		t.Fatalf("wrap retrans = %s", d)
	}
	// An old sequence across the wrap is a duplicate, not a new gap.
	if d := feed(e, 65534, false, 55); d != Duplicate {
		t.Fatalf("wrap duplicate = %s", d)
	}
}
