// Command headtrack-demo simulates a jittery head-tracking stream and
// compares a naive renderer (use the newest arrived pose) against
// headtrack.Smoother on the same data.
package main

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"time"

	"headtrack"
)

type packet struct {
	arrival time.Time
	src     time.Time
	pose    headtrack.Pose
}

func trajectory(t time.Duration) headtrack.Pose {
	s := t.Seconds()
	yaw := 0.5 * math.Sin(2*math.Pi*0.2*s)
	switch {
	case s >= 2.0 && s < 2.2: // a real fast head turn: 90 deg in 200 ms
		yaw += (math.Pi / 2) * (s - 2.0) / 0.2
	case s >= 2.2:
		yaw += math.Pi / 2
	}
	return headtrack.Pose{Yaw: yaw}
}

func main() {
	t0 := time.Unix(1_700_000_000, 0)
	rng := rand.New(rand.NewSource(7))

	var packets []packet
	for i := 0; i < 500; i++ { // 100 Hz source, 5 s
		src := t0.Add(time.Duration(i) * 10 * time.Millisecond)
		delay := 15*time.Millisecond + time.Duration(rng.Intn(120))*time.Millisecond
		if src.Sub(t0) > 3*time.Second && src.Sub(t0) < 3500*time.Millisecond {
			delay += 500 * time.Millisecond // a 500 ms network stall
		}
		packets = append(packets, packet{arrival: src.Add(delay), src: src, pose: trajectory(src.Sub(t0))})
		if rng.Intn(10) == 0 { // 10% retransmissions
			packets = append(packets, packet{arrival: src.Add(delay + 25*time.Millisecond), src: src, pose: trajectory(src.Sub(t0))})
		}
	}
	sort.Slice(packets, func(i, j int) bool { return packets[i].arrival.Before(packets[j].arrival) })

	smoother := headtrack.NewSmoother(headtrack.DefaultConfig())
	frame := time.Second / 60
	di := 0
	naive, smooth := headtrack.Pose{}, headtrack.Pose{}
	maxNaive, maxSmooth := 0.0, 0.0

	fmt.Println("  time   src-yaw  naive-yaw  smooth-yaw")
	for f := 0; f < 300; f++ {
		now := t0.Add(time.Duration(f) * frame)
		prevNaive, prevSmooth := naive, smooth
		for di < len(packets) && !packets[di].arrival.After(now) {
			naive = packets[di].pose // naive: jump to whatever just arrived
			smoother.Add(packets[di].src, packets[di].pose)
			di++
		}
		smooth = smoother.PoseAt(now)
		if f > 0 {
			maxNaive = math.Max(maxNaive, math.Abs(headtrack.Degrees(naive.Yaw-prevNaive.Yaw)))
			maxSmooth = math.Max(maxSmooth, math.Abs(headtrack.Degrees(smooth.Yaw-prevSmooth.Yaw)))
		}
		if f%15 == 0 {
			fmt.Printf("%5.2fs  %7.1f  %9.1f  %10.1f (deg)\n",
				float64(f)/60, headtrack.Degrees(trajectory(now.Sub(t0)).Yaw),
				headtrack.Degrees(naive.Yaw), headtrack.Degrees(smooth.Yaw))
		}
	}
	fmt.Printf("\nmax per-frame jump: naive %.1f deg, smoothed %.1f deg\n", maxNaive, maxSmooth)
}
