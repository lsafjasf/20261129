package headtrack

import (
	"math"
	"math/rand"
	"sort"
	"testing"
	"time"
)

type delivery struct {
	arrival time.Time
	src     time.Time
	pose    Pose
}

// feed builds source samples at rateHz for a trajectory fn, each delayed
// by delayFn, sorted by arrival time like a real jittery network.
func feed(rateHz float64, dur time.Duration, fn func(time.Duration) Pose, delayFn func(int) time.Duration) []delivery {
	n := int(dur.Seconds() * rateHz)
	out := make([]delivery, 0, n)
	for i := 0; i < n; i++ {
		src := t0.Add(time.Duration(float64(i) / rateHz * float64(time.Second)))
		out = append(out, delivery{
			arrival: src.Add(delayFn(i)),
			src:     src,
			pose:    fn(time.Duration(float64(i) / rateHz * float64(time.Second))),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].arrival.Before(out[j].arrival) })
	return out
}

// render drives a smoother at a fixed cadence over [start, end].
func render(cfg Config, dl []delivery, start, end time.Time, frame time.Duration) ([]Pose, []time.Time) {
	s := NewSmoother(cfg)
	var outs []Pose
	var times []time.Time
	di := 0
	for now := start; !now.After(end); now = now.Add(frame) {
		for di < len(dl) && !dl[di].arrival.After(now) {
			s.Add(dl[di].src, dl[di].pose)
			di++
		}
		outs = append(outs, s.PoseAt(now))
		times = append(times, now)
	}
	return outs, times
}

// naiveRenderer mimics a renderer with no jitter buffer: it always uses
// the newest pose that has arrived so far.
func naiveRenderer(dl []delivery, start, end time.Time, frame time.Duration) []Pose {
	var outs []Pose
	di := 0
	latest := Pose{}
	for now := start; !now.After(end); now = now.Add(frame) {
		for di < len(dl) && !dl[di].arrival.After(now) {
			latest = dl[di].pose
			di++
		}
		outs = append(outs, latest)
	}
	return outs
}

func maxFrameJump(outs []Pose) float64 {
	m := 0.0
	for i := 1; i < len(outs); i++ {
		if d := angularDist(outs[i-1], outs[i]); d > m {
			m = d
		}
	}
	return m
}

func swayPose(d time.Duration) Pose {
	t := d.Seconds()
	return Pose{Yaw: 0.6*math.Sin(2*math.Pi*0.25*t) + 0.2*math.Sin(2*math.Pi*0.9*t)}
}

// The headline requirement: bursty, jittered delivery must not make the
// sound image lurch. A naive renderer jumps when a burst lands; the
// smoother must stay close to the constant-delay trajectory.
func TestJitterDoesNotWhipPanSpeed(t *testing.T) {
	cfg := DefaultConfig()
	frame := time.Second / 60
	start := t0.Add(500 * time.Millisecond)
	end := t0.Add(4 * time.Second)

	steady := feed(100, 4500*time.Millisecond, swayPose, func(int) time.Duration { return 60 * time.Millisecond })
	rng := rand.New(rand.NewSource(42))
	jittered := feed(100, 4500*time.Millisecond, swayPose, func(int) time.Duration {
		return 10*time.Millisecond + time.Duration(rng.Intn(140))*time.Millisecond
	})

	smoothSteady, _ := render(cfg, steady, start, end, frame)
	smoothJitter, _ := render(cfg, jittered, start, end, frame)
	naive := naiveRenderer(jittered, start, end, frame)

	naiveJump := maxFrameJump(naive)
	smoothJump := maxFrameJump(smoothJitter)
	if smoothJump > naiveJump*0.6 {
		t.Fatalf("smoothed max frame jump %.4f rad not much better than naive %.4f", smoothJump, naiveJump)
	}
	if limit := cfg.MaxTrackRate*frame.Seconds() + 1e-9; smoothJump > limit {
		t.Fatalf("frame jump %.4f exceeds slew limit %.4f", smoothJump, limit)
	}

	// Jitter changes arrival times, not the source timeline: after warm-up
	// the jittered render must hug the constant-delay render.
	worst := 0.0
	for i := range smoothSteady {
		if d := angularDist(smoothSteady[i], smoothJitter[i]); d > worst {
			worst = d
		}
	}
	if worst > 0.2 {
		t.Fatalf("jittered output deviates %.4f rad from steady output", worst)
	}
}

// When the stream stalls, the output may coast on the last real velocity
// for at most MaxExtrapolation, then it must stop and hold.
func TestExtrapolationIsBounded(t *testing.T) {
	cfg := DefaultConfig()
	const yawRate = 2.0 // rad/s, a genuine fast turn
	turn := func(d time.Duration) Pose { return Pose{Yaw: yawRate * d.Seconds()} }
	dl := feed(100, time.Second, turn, func(int) time.Duration { return 40 * time.Millisecond })

	frame := time.Second / 60
	stallAt := t0.Add(time.Second + 40*time.Millisecond) // last arrival
	outs, times := render(cfg, dl, t0, stallAt.Add(1500*time.Millisecond), frame)

	lastYaw := yawRate * 0.99 // source pose of the final sample
	ceiling := lastYaw + yawRate*cfg.MaxExtrapolation.Seconds() + 0.05
	for i, o := range outs {
		if o.Yaw > ceiling {
			t.Fatalf("frame %d: yaw %.4f overshoots extrapolation ceiling %.4f", i, o.Yaw, ceiling)
		}
	}
	// Well past the extrapolation window the pose must be frozen
	// (the spring converges exponentially, so allow a long settle tail).
	holdFrom := stallAt.Add(cfg.MaxExtrapolation + 8*cfg.SlowTau)
	for i := 1; i < len(outs); i++ {
		if times[i].Before(holdFrom) {
			continue
		}
		if d := angularDist(outs[i-1], outs[i]); d > 1e-4 {
			t.Fatalf("output still moving at %v: step=%v", times[i].Sub(t0), d)
		}
	}
	// It must also have coasted noticeably past the last buffered pose,
	// not frozen instantly at the stall.
	final := outs[len(outs)-1].Yaw
	if final < lastYaw+yawRate*cfg.MaxExtrapolation.Seconds()*0.5 {
		t.Fatalf("final yaw %.4f: extrapolation barely engaged (last sample %.4f)", final, lastYaw)
	}
}

// A sensor re-sending an unchanged pose (plus outright retransmissions)
// must read as a still head: no drift, no phantom velocity.
func TestRepeatedPosesHoldStill(t *testing.T) {
	cfg := DefaultConfig()
	still := Pose{Yaw: 0.5, Pitch: -0.2}
	var dl []delivery
	for i := 0; i < 100; i++ {
		src := t0.Add(time.Duration(i) * 10 * time.Millisecond)
		dl = append(dl, delivery{arrival: src.Add(30 * time.Millisecond), src: src, pose: still})
		dl = append(dl, delivery{arrival: src.Add(70 * time.Millisecond), src: src, pose: still}) // retransmit
	}
	outs, _ := render(cfg, dl, t0.Add(100*time.Millisecond), t0.Add(1500*time.Millisecond), time.Second/60)
	for i, o := range outs {
		if d := angularDist(o, still); d > 1e-9 {
			t.Fatalf("frame %d drifted %.6f rad from the repeated pose", i, d)
		}
	}
}

// A genuine fast turn (distinct poses, high rate) must engage the fast
// time constant and settle quickly, unlike repeated poses.
func TestFastTurnTracksQuickly(t *testing.T) {
	cfg := DefaultConfig()
	traj := func(d time.Duration) Pose {
		ms := d.Milliseconds()
		switch {
		case ms < 500:
			return Pose{}
		case ms < 650: // 1.5 rad in 150 ms = 10 rad/s
			return Pose{Yaw: 1.5 * float64(ms-500) / 150}
		default:
			return Pose{Yaw: 1.5}
		}
	}
	dl := feed(200, 2*time.Second, traj, func(int) time.Duration { return 40 * time.Millisecond })
	frame := time.Second / 60
	outs, times := render(cfg, dl, t0, t0.Add(2*time.Second), frame)

	// The turn ends at t=650ms; with ~90ms playout delay the output should
	// reach 80% of it well within 400ms of that.
	deadline := t0.Add(650*time.Millisecond + cfg.TargetDelay + 350*time.Millisecond)
	reached := false
	for i, o := range outs {
		if times[i].After(deadline) {
			break
		}
		if o.Yaw >= 1.2 {
			reached = true
			break
		}
	}
	if !reached {
		t.Fatal("fast turn was not tracked within the deadline")
	}
	final := outs[len(outs)-1].Yaw
	if math.Abs(final-1.5) > 0.05 {
		t.Fatalf("final yaw %.4f, want ~1.5", final)
	}
}

// After a stall the stream recovers with a burst of backlogged samples.
// The output must catch up continuously and never teleport.
func TestRecoveryDoesNotJump(t *testing.T) {
	cfg := DefaultConfig()
	const yawRate = 1.0
	traj := func(d time.Duration) Pose { return Pose{Yaw: yawRate * d.Seconds()} }

	stall := 600 * time.Millisecond
	var dl []delivery
	for i := 0; i < 200; i++ {
		src := t0.Add(time.Duration(i) * 10 * time.Millisecond)
		arr := src.Add(30 * time.Millisecond)
		if src.After(t0.Add(time.Second)) {
			arr = arr.Add(stall) // everything after t=1s lands 600ms late, as a burst
		}
		dl = append(dl, delivery{arrival: arr, src: src, pose: traj(src.Sub(t0))})
	}
	sort.Slice(dl, func(i, j int) bool { return dl[i].arrival.Before(dl[j].arrival) })

	frame := time.Second / 60
	outs, _ := render(cfg, dl, t0, t0.Add(4*time.Second), frame)

	limit := cfg.MaxTrackRate*frame.Seconds() + 1e-9
	if j := maxFrameJump(outs); j > limit {
		t.Fatalf("recovery jumped %.4f rad in one frame, limit %.4f", j, limit)
	}
	// Given time, it must reconverge onto the (still moving) trajectory.
	final := outs[len(outs)-1].Yaw
	want := yawRate*1.99 - yawRate*cfg.MaxDelay.Seconds()
	if final < want {
		t.Fatalf("after recovery final yaw %.4f lags trajectory floor %.4f", final, want)
	}
}
