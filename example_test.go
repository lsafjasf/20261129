package trickplay_test

import (
	"fmt"
	"time"

	"github.com/lsafjasf/20261129"
)

func ExampleScrubber() {
	origin := 10 * time.Second
	timeline, err := trickplay.Build([]trickplay.Rendition{{
		ID:     "720p",
		Width:  1280,
		Height: 720,
		Keyframes: []trickplay.Keyframe{
			{PTS: 10 * time.Second},
			{PTS: 12 * time.Second},
			{PTS: 15 * time.Second},
			{PTS: 12*time.Minute + 10*time.Second},
		},
	}}, trickplay.BuildOptions{Origin: &origin, Duration: 30 * time.Minute})
	if err != nil {
		panic(err)
	}

	scrubber, err := trickplay.NewScrubber(timeline, 8, 10*time.Minute)
	if err != nil {
		panic(err)
	}
	thumbnail, ok := scrubber.SeekWall(15 * time.Second)
	if !ok {
		panic("no thumbnail")
	}
	fmt.Println(thumbnail.MainTime)
	// Output: 12m0s
}
