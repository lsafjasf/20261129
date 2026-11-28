package temporalalign

import (
	"fmt"
	"time"
)

func ExampleAligner_Align() {
	k := [9]float64{32, 0, 8, 0, 32, 4, 0, 0, 1}
	color := ColorFrame{ID: 1, Time: 50 * time.Millisecond, Width: 16, Height: 8, K: k, Pose: identityPoseAt(0)}
	target := View{Width: 16, Height: 8, K: k, Pose: color.Pose}
	depth := make([]float32, 16*8)
	for index := range depth {
		depth[index] = 1
	}
	frames := []DepthFrame{
		{ID: 10, Time: 45 * time.Millisecond, Width: 16, Height: 8, K: k, Pose: identityPoseAt(-0.01), Depth: depth},
		{ID: 20, Time: 55 * time.Millisecond, Width: 16, Height: 8, K: k, Pose: identityPoseAt(0.01), Depth: depth},
	}

	aligner := NewAligner(AlignerConfig{MaxTimeDelta: 10 * time.Millisecond, TileWidth: 8, TileHeight: 8})
	evidence, err := aligner.Align(color, frames, target)
	if err != nil {
		fmt.Println(err)
		return
	}
	tile := evidence.Tiles[0][0]
	fmt.Printf("before=%d after=%d candidates=%d\n", tile.BeforeID, tile.AfterID, len(tile.Candidates))
	// Output: before=10 after=20 candidates=2
}
