package headtrack

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Unix(1_700_000_000, 0)

func at(ms int64) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

func TestDuplicateTimestampsAreDropped(t *testing.T) {
	b := newSampleBuffer(16, time.Second)
	b.add(at(0), Pose{Yaw: 1})
	b.add(at(0), Pose{Yaw: 2}) // retransmission with a different value
	b.add(at(10), Pose{Yaw: 1})
	b.add(at(10), Pose{Yaw: 1}) // exact retransmission
	if len(b.samples) != 2 {
		t.Fatalf("got %d samples, want 2", len(b.samples))
	}
	if got := b.samples[0].pose.Yaw; got != 1 {
		t.Fatalf("duplicate timestamp overwrote sample, yaw=%v", got)
	}
}

func TestOutOfOrderInsertKeepsTimeline(t *testing.T) {
	b := newSampleBuffer(16, time.Second)
	b.add(at(20), Pose{Yaw: 2})
	b.add(at(0), Pose{Yaw: 0})
	b.add(at(10), Pose{Yaw: 1})
	p, ok := b.at(at(15))
	if !ok {
		t.Fatal("empty buffer")
	}
	if math.Abs(p.Yaw-1.5) > 1e-9 {
		t.Fatalf("interpolated yaw=%v, want 1.5", p.Yaw)
	}
}

func TestVelocityIsZeroForRepeatedPoses(t *testing.T) {
	b := newSampleBuffer(16, time.Second)
	for i := int64(0); i < 20; i++ {
		b.add(at(i*10), Pose{Yaw: 0.7, Pitch: 0.1})
	}
	if v := b.velocity(1e-4, time.Millisecond, 40); speed(v) != 0 {
		t.Fatalf("repeated poses produced velocity %v", v)
	}
}

func TestVelocityReflectsRealTurn(t *testing.T) {
	b := newSampleBuffer(16, time.Second)
	// A still head, then a genuine 3 rad/s turn.
	for i := int64(0); i < 10; i++ {
		b.add(at(i*10), Pose{Yaw: 0})
	}
	for i := int64(10); i < 20; i++ {
		b.add(at(i*10), Pose{Yaw: 0.03 * float64(i-9)})
	}
	v := b.velocity(1e-4, time.Millisecond, 40)
	if math.Abs(v.Yaw-3) > 0.2 {
		t.Fatalf("yaw rate=%v, want ~3 rad/s", v.Yaw)
	}
}

func TestInterpolationTakesShortPathAcrossWrap(t *testing.T) {
	b := newSampleBuffer(16, time.Second)
	b.add(at(0), Pose{Yaw: math.Pi - 0.05})
	b.add(at(10), Pose{Yaw: -math.Pi + 0.05})
	p, _ := b.at(at(5))
	if math.Abs(math.Abs(p.Yaw)-math.Pi) > 1e-9 {
		t.Fatalf("midpoint yaw=%v, want ±pi (short path)", p.Yaw)
	}
}
