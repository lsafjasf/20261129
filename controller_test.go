package jitterbuf

import (
	"testing"
	"time"
)

const (
	testRate  = 48000
	testFrame = 960
	testRateP = 20 * time.Millisecond
)

func TestHysteresisStableUnderPeriodicJitter(t *testing.T) {
	cfg := DefaultConfig(testRate, testFrame)
	cfg.MinJitterSamples = 0
	c, err := NewWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Unix(1_700_000_000, 0)
	expands, contracts := 0, 0
	previousTarget := cfg.BaselineSamples
	var lastChange time.Time

	for i := 0; i < 250; i++ {
		jitter := time.Duration(0)
		if i%2 == 1 {
			jitter = 10 * time.Millisecond
		}
		arrival := base.Add(time.Duration(i)*testRateP + jitter)
		obs := Observation{
			Seq:               uint64(i),
			Arrival:           arrival,
			MediaStartSamples: int64(i) * testFrame,
			Deadline:          arrival.Add(50 * time.Millisecond),
			BufferedSamples:   3 * testFrame,
		}
		d := c.Observe(obs)
		if d.TargetSamples%testFrame != 0 || d.TargetDeltaSamples%testFrame != 0 {
			t.Fatalf("non-frame-aligned decision at packet %d: %+v", i, d)
		}
		if d.TargetSamples != previousTarget {
			if !lastChange.IsZero() && arrival.Sub(lastChange) < cfg.DownCooldown {
				t.Fatalf("target change inside cooldown at packet %d: %+v", i, d)
			}
			switch d.Action {
			case ActionExpand:
				expands++
			case ActionContract:
				contracts++
			}
			previousTarget = d.TargetSamples
			lastChange = arrival
		}
	}

	if expands == 0 {
		t.Fatal("jitter did not expand the target")
	}
	if expands > 2 || contracts != 0 {
		t.Fatalf("target flapped: expands=%d contracts=%d target=%d", expands, contracts, c.target)
	}
	if c.target < cfg.BaselineSamples {
		t.Fatalf("target below baseline: %d", c.target)
	}
}

func TestRecoveryDrainsTargetAndQueue(t *testing.T) {
	cfg := DefaultConfig(testRate, testFrame)
	cfg.DrainCooldown = 100 * time.Millisecond
	cfg.DownCooldown = 100 * time.Millisecond
	cfg.HealthyFor = 600 * time.Millisecond
	c, err := NewWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Unix(1_700_000_000, 0)
	arrivalFor := func(i int) time.Time {
		return base.Add(time.Duration(i) * testRateP)
	}
	queue := int64(2 * testFrame)
	seq := uint64(0)
	nextAt := func() time.Time {
		at := arrivalFor(int(seq))
		seq++
		return at
	}

	// Prime the controller with a healthy stream.
	for i := 0; i < 20; i++ {
		at := nextAt()
		obs := Observation{
			Seq:               seq - 1,
			Arrival:           at,
			MediaStartSamples: int64(seq-1) * testFrame,
			Deadline:          at.Add(50 * time.Millisecond),
			BufferedSamples:   queue,
		}
		queue += testFrame // enqueue
		queue -= testFrame // one frame rendered
		d := c.Observe(obs)
		queue -= d.ShedSamples
	}

	// Bursty loss plus deadlines missed while the queue is backed up.
	for i := 0; i < 50; i++ {
		if i%5 == 4 {
			seq += 3
		}
		at := nextAt()
		deadline := at.Add(50 * time.Millisecond)
		if i%5 == 4 {
			deadline = at.Add(-20 * time.Millisecond)
		}
		obs := Observation{
			Seq:               seq - 1,
			Arrival:           at,
			MediaStartSamples: int64(seq-1) * testFrame,
			Deadline:          deadline,
			BufferedSamples:   queue,
		}
		queue += testFrame
		queue -= testFrame
		d := c.Observe(obs)
		if d.ShedSamples != 0 {
			t.Fatalf("shed while network unhealthy: %+v", d)
		}
		queue -= d.ShedSamples
		queue = min64(queue+2*testFrame, 12*testFrame)
	}
	if c.target <= cfg.BaselineSamples {
		t.Fatalf("stress did not raise target: %d", c.target)
	}

	// Throughput and latency are healthy again, but the queue is still deep.
	// The controller must both lower the target and request frame-aligned
	// shedding until the retained latency is bounded.
	recoveredAt := time.Time{}
	shedSeen := false
	for i := 0; i < 600; i++ {
		at := nextAt()
		obs := Observation{
			Seq:               seq - 1,
			Arrival:           at,
			MediaStartSamples: int64(seq-1) * testFrame,
			Deadline:          at.Add(80 * time.Millisecond),
			BufferedSamples:   queue,
		}
		queue += testFrame
		queue -= testFrame
		d := c.Observe(obs)
		if d.ShedSamples%testFrame != 0 || d.ShedSamples > cfg.MaxDrainStepSamples {
			t.Fatalf("bad shed at packet %d: %+v", i, d)
		}
		if d.ShedSamples > 0 {
			shedSeen = true
		}
		if d.CrossfadeSamples > d.ShedSamples {
			t.Fatalf("crossfade exceeds shed at packet %d: %+v", i, d)
		}
		queue -= d.ShedSamples
		if c.target <= cfg.BaselineSamples && recoveredAt.IsZero() {
			recoveredAt = at
		}
	}
	if recoveredAt.IsZero() {
		t.Fatalf("target did not return to baseline: target=%d queue=%d", c.target, queue)
	}
	if recoveredAt.Sub(base) > 8*time.Second {
		t.Fatalf("recovery took too long: %s", recoveredAt.Sub(base))
	}
	if !shedSeen {
		t.Fatal("deep queue was never shed")
	}
	if queue > cfg.BaselineSamples+cfg.DrainBandSamples+cfg.MaxDrainStepSamples {
		t.Fatalf("queue stayed high after recovery: target=%d queue=%d", c.target, queue)
	}
	if c.target > cfg.BaselineSamples {
		t.Fatalf("target stayed high: %d", c.target)
	}
}

func TestDeadlineMissExpandsImmediately(t *testing.T) {
	c := New(testRate, testFrame)
	base := time.Unix(1_700_000_000, 0)
	expanded := false
	for i := 0; i < 3; i++ {
		at := base.Add(time.Duration(i) * testRateP)
		d := c.Observe(Observation{
			Seq:               uint64(i),
			Arrival:           at,
			MediaStartSamples: int64(i) * testFrame,
			Deadline:          at.Add(-10 * time.Millisecond),
			BufferedSamples:   testFrame,
		})
		expanded = expanded || d.Action == ActionExpand
	}
	if !expanded || c.target <= c.cfg.BaselineSamples {
		t.Fatalf("deadline miss did not expand: target=%d", c.target)
	}
}

func TestDuplicateArrivalDoesNotChangeTarget(t *testing.T) {
	c := New(testRate, testFrame)
	base := time.Unix(1_700_000_000, 0)
	for i := 0; i < 6; i++ {
		at := base.Add(time.Duration(i) * testRateP)
		d := c.Observe(Observation{
			Seq:               uint64(i),
			Arrival:           at,
			MediaStartSamples: int64(i) * testFrame,
			Deadline:          at.Add(50 * time.Millisecond),
			BufferedSamples:   2 * testFrame,
		})
		if d.TargetDeltaSamples != 0 {
			t.Fatalf("clean stream changed target: %+v", d)
		}
	}
	before := c.target
	lateAt := base.Add(6 * testRateP)
	d := c.Observe(Observation{
		Seq:               5,
		Arrival:           lateAt,
		MediaStartSamples: 5 * testFrame,
		Deadline:          lateAt.Add(-30 * time.Millisecond),
		BufferedSamples:   10 * testFrame,
	})
	if c.target != before || d.TargetDeltaSamples != 0 || d.ShedSamples != 0 {
		t.Fatalf("duplicate influenced controller: %+v target=%d", d, c.target)
	}
}

func TestConfigRejectsMisalignedBoostCaps(t *testing.T) {
	cfg := DefaultConfig(testRate, testFrame)
	cfg.MaxLossBoostSamples = testFrame + 1
	if _, err := NewWithConfig(cfg); err == nil {
		t.Fatal("expected validation error")
	}
}
