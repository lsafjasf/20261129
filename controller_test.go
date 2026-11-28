package keyreq

import (
	"testing"
	"time"
)

func testConfig() Config {
	return Config{
		MinRequestInterval:   200 * time.Millisecond,
		InitialRetryDelay:    300 * time.Millisecond,
		MaxRetryDelay:        2 * time.Second,
		RetryBackoff:         2,
		BadFramesToRequest:   3,
		LowBufferMargin:      500 * time.Millisecond,
		CriticalBufferMargin: 100 * time.Millisecond,
		DeepReferenceDepth:   3,
	}
}

func keyframe(id uint64, at time.Duration) Frame {
	return Frame{
		ID:           id,
		At:           at,
		Keyframe:     true,
		IsReference:  true,
		BufferMargin: 2 * time.Second,
	}
}

func TestCorruptReferenceRequestsImmediatelyAndRecordsRecovery(t *testing.T) {
	c := New(testConfig())
	if got := c.Observe(keyframe(1, 0)); got.ShouldSend() {
		t.Fatalf("clean keyframe requested PLI: %+v", got)
	}
	if got := c.Observe(Frame{
		ID: 2, At: 20 * time.Millisecond, IsReference: true,
		References: []uint64{1}, BufferMargin: time.Second,
	}); got.ShouldSend() {
		t.Fatalf("clean inter frame requested PLI: %+v", got)
	}

	got := c.Observe(Frame{
		ID: 3, At: 40 * time.Millisecond, Corrupt: true, IsReference: true,
		References: []uint64{2}, BufferMargin: time.Second,
	})
	if got.Action != ActionRequest || !containsReason(got.Reasons, ReasonReferenceDamage) {
		t.Fatalf("corrupt reference decision = %+v", got)
	}
	if got.RetryIn != 300*time.Millisecond {
		t.Fatalf("retry in = %v, want 300ms", got.RetryIn)
	}

	for i, at := range []time.Duration{100 * time.Millisecond, 150 * time.Millisecond} {
		got = c.Observe(Frame{
			ID: uint64(4 + i), At: at, Corrupt: true, IsReference: true,
			BufferMargin: time.Second,
		})
		if got.ShouldSend() {
			t.Fatalf("packet %d caused a duplicate PLI: %+v", i, got)
		}
	}

	got = c.Tick(340*time.Millisecond, time.Second)
	if got.Action != ActionRetest || !containsReason(got.Reasons, ReasonRetestTimeout) {
		t.Fatalf("retest decision = %+v", got)
	}
	if got = c.Tick(400*time.Millisecond, time.Second); got.ShouldSend() {
		t.Fatalf("retest repeated before deadline: %+v", got)
	}

	c.Observe(keyframe(10, 700*time.Millisecond))
	events := c.Events()
	if len(events) != 3 {
		t.Fatalf("events = %+v, want 2 requests and 1 recovery", events)
	}
	if events[0].Kind != EventRequest || events[0].Attempt != 1 ||
		events[0].FrameID != 3 {
		t.Fatalf("first request record = %+v", events[0])
	}
	if events[1].Kind != EventRequest || events[1].Attempt != 2 {
		t.Fatalf("retest record = %+v", events[1])
	}
	recovery := events[2]
	if recovery.Kind != EventRecovery || recovery.FrameID != 10 ||
		recovery.Requests != 2 || recovery.Outage != 660*time.Millisecond {
		t.Fatalf("recovery record = %+v", recovery)
	}
	if pending := c.Pending(); pending.Active {
		t.Fatalf("pending after recovery = %+v", pending)
	}
}

func TestNonReferenceDamageUsesConsecutiveThreshold(t *testing.T) {
	c := New(testConfig())
	c.Observe(keyframe(1, 0))

	for i, at := range []time.Duration{
		100 * time.Millisecond,
		110 * time.Millisecond,
		120 * time.Millisecond,
	} {
		got := c.Observe(Frame{
			ID: uint64(2 + i), At: at, Corrupt: true,
			BufferMargin: 2 * time.Second,
		})
		if i < 2 && got.ShouldSend() {
			t.Fatalf("bad frame %d requested before threshold: %+v", i, got)
		}
		if i == 2 {
			if got.Action != ActionRequest ||
				!containsReason(got.Reasons, ReasonConsecutiveDamage) {
				t.Fatalf("threshold decision = %+v", got)
			}
		}
	}

	for i := 0; i < 10; i++ {
		got := c.Observe(Frame{
			ID: uint64(10 + i), At: 130*time.Millisecond +
				time.Duration(i)*time.Millisecond,
			Corrupt: true, BufferMargin: 2 * time.Second,
		})
		if got.ShouldSend() {
			t.Fatalf("bad packet %d caused request flood: %+v", i, got)
		}
	}

	requests := countEvents(c.Events(), EventRequest)
	if requests != 1 {
		t.Fatalf("requests = %d, want exactly one", requests)
	}
}

func TestPropagationFromKnownCorruptReference(t *testing.T) {
	c := New(testConfig())
	c.Observe(keyframe(1, 0))
	c.Observe(Frame{
		ID: 2, At: 20 * time.Millisecond, References: []uint64{1},
		BufferMargin: time.Second,
	})

	got := c.Observe(Frame{
		ID: 3, At: 40 * time.Millisecond, Corrupt: true, IsReference: false,
		BufferMargin: time.Second,
	})
	if got.ShouldSend() {
		t.Fatalf("single non-reference corruption requested PLI: %+v", got)
	}

	got = c.Observe(Frame{
		ID: 4, At: 60 * time.Millisecond, IsReference: true,
		References: []uint64{3}, BufferMargin: time.Second,
	})
	if got.Action != ActionRequest ||
		!containsReason(got.Reasons, ReasonPropagation) {
		t.Fatalf("propagation decision = %+v", got)
	}
}

func TestCriticalBufferRequestsAnyDamageAndUsesMinimumRetest(t *testing.T) {
	cfg := testConfig()
	cfg.BadFramesToRequest = 10
	c := New(cfg)
	c.Observe(keyframe(1, 0))

	got := c.Observe(Frame{
		ID: 2, At: 10 * time.Millisecond, Corrupt: true,
		BufferMargin: 50 * time.Millisecond,
	})
	if got.Action != ActionRequest ||
		!containsReason(got.Reasons, ReasonBufferPressure) {
		t.Fatalf("critical buffer decision = %+v", got)
	}
	if got.RetryIn != 200*time.Millisecond {
		t.Fatalf("critical retest delay = %v, want 200ms", got.RetryIn)
	}

	got = c.Tick(210*time.Millisecond, 50*time.Millisecond)
	if got.Action != ActionRetest || got.RetryIn != 200*time.Millisecond {
		t.Fatalf("critical retest = %+v", got)
	}
}

func TestDeepReferenceShortensRetestDelay(t *testing.T) {
	cfg := testConfig()
	cfg.MinRequestInterval = 100 * time.Millisecond
	cfg.InitialRetryDelay = time.Second
	cfg.MaxRetryDelay = 4 * time.Second
	c := New(cfg)

	c.Observe(keyframe(1, 0))
	for id := uint64(2); id <= 4; id++ {
		c.Observe(Frame{
			ID: id, At: time.Duration(id) * 10 * time.Millisecond,
			IsReference: true, References: []uint64{id - 1},
			BufferMargin: 2 * time.Second,
		})
	}
	got := c.Observe(Frame{
		ID: 5, At: 60 * time.Millisecond, Corrupt: true, IsReference: true,
		References: []uint64{4}, BufferMargin: 2 * time.Second,
	})
	if got.Action != ActionRequest {
		t.Fatalf("deep corrupt reference decision = %+v", got)
	}
	if got.RetryIn != 500*time.Millisecond {
		t.Fatalf("deep reference retest = %v, want 500ms", got.RetryIn)
	}
	if requests := countEvents(c.Events(), EventRequest); requests != 1 {
		t.Fatalf("request count = %d", requests)
	}
}

func TestLowBufferLowersConsecutiveThreshold(t *testing.T) {
	c := New(testConfig())
	c.Observe(keyframe(1, 0))

	first := c.Observe(Frame{
		ID: 2, At: 100 * time.Millisecond, Corrupt: true,
		BufferMargin: 400 * time.Millisecond,
	})
	if first.ShouldSend() {
		t.Fatalf("first bad frame requested despite reduced threshold: %+v", first)
	}
	second := c.Observe(Frame{
		ID: 3, At: 120 * time.Millisecond, Corrupt: true,
		BufferMargin: 400 * time.Millisecond,
	})
	if second.Action != ActionRequest ||
		!containsReason(second.Reasons, ReasonConsecutiveDamage) ||
		!containsReason(second.Reasons, ReasonBufferPressure) {
		t.Fatalf("low-buffer threshold decision = %+v", second)
	}
}

func TestCorruptKeyframeIsNotRecovery(t *testing.T) {
	c := New(testConfig())
	c.Observe(keyframe(1, 0))
	got := c.Observe(Frame{
		ID: 2, At: 100 * time.Millisecond, Keyframe: true,
		Corrupt: true, IsReference: true, BufferMargin: time.Second,
	})
	if got.Action != ActionRequest {
		t.Fatalf("corrupt keyframe decision = %+v", got)
	}
	if countEvents(c.Events(), EventRecovery) != 0 {
		t.Fatalf("corrupt keyframe was recorded as recovery: %+v", c.Events())
	}
	if pending := c.Pending(); !pending.Active || pending.Requests != 1 {
		t.Fatalf("pending after corrupt keyframe = %+v", pending)
	}
}

func TestRequestSuppressionAcrossQuickRecovery(t *testing.T) {
	c := New(testConfig())
	c.Observe(keyframe(1, 0))
	first := c.Observe(Frame{
		ID: 2, At: 100 * time.Millisecond, Corrupt: true, IsReference: true,
		BufferMargin: time.Second,
	})
	if first.Action != ActionRequest {
		t.Fatalf("first request = %+v", first)
	}
	c.Observe(keyframe(3, 150*time.Millisecond))

	got := c.Observe(Frame{
		ID: 4, At: 160 * time.Millisecond, Corrupt: true, IsReference: true,
		BufferMargin: time.Second,
	})
	if got.ShouldSend() || got.RetryIn != 140*time.Millisecond {
		t.Fatalf("request bypassed global interval: %+v", got)
	}
	got = c.Tick(300*time.Millisecond, time.Second)
	if got.Action != ActionRequest {
		t.Fatalf("deferred request not emitted after interval: %+v", got)
	}
	if requests := countEvents(c.Events(), EventRequest); requests != 2 {
		t.Fatalf("request count = %d, want 2", requests)
	}
}

func containsReason(reasons []Reason, want Reason) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func countEvents(events []Event, kind EventKind) int {
	count := 0
	for _, event := range events {
		if event.Kind == kind {
			count++
		}
	}
	return count
}
