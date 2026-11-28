package temporalalign

import (
	"testing"
	"time"
)

func identityPoseAt(x float64) [16]float64 {
	pose := [16]float64{1, 0, 0, x, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	return pose
}

func testIntrinsics() [9]float64 {
	return [9]float64{50, 0, 16, 0, 50, 8, 0, 0, 1}
}

func syntheticDepthFrame(id int, timestamp time.Duration, x float64, corruptTile int) DepthFrame {
	const width = 32
	const height = 16
	depth := make([]float32, width*height)
	for y := 0; y < height; y++ {
		for px := 0; px < width; px++ {
			value := float32(1.0)
			if corruptTile >= 0 && px >= corruptTile*16 && px < (corruptTile+1)*16 {
				value = 1.25
			}
			depth[y*width+px] = value
		}
	}
	return DepthFrame{
		ID:     id,
		Time:   timestamp,
		Width:  width,
		Height: height,
		K:      testIntrinsics(),
		Pose:   identityPoseAt(x),
		Depth:  depth,
	}
}

func TestAlignSelectsLocalBeforeAndAfterCandidates(t *testing.T) {
	target := View{Width: 32, Height: 16, K: testIntrinsics(), Pose: identityPoseAt(0)}
	color := ColorFrame{ID: 100, Time: 50 * time.Millisecond, Width: 32, Height: 16, K: testIntrinsics(), Pose: target.Pose}
	frames := []DepthFrame{
		syntheticDepthFrame(10, 10*time.Millisecond, -0.06, 0),
		syntheticDepthFrame(40, 40*time.Millisecond, -0.02, 1),
		syntheticDepthFrame(60, 60*time.Millisecond, 0.02, -1),
		syntheticDepthFrame(90, 90*time.Millisecond, 0.06, -1),
	}
	aligner := NewAligner(AlignerConfig{
		MaxTimeDelta:    50 * time.Millisecond,
		TileWidth:       16,
		TileHeight:      16,
		DepthTolerance:  0.05,
		OcclusionWeight: 2,
		TimeWeight:      0.1,
	})

	evidence, err := aligner.Align(color, frames, target)
	if err != nil {
		t.Fatalf("Align returned error: %v", err)
	}
	if len(evidence.Tiles) != 1 || len(evidence.Tiles[0]) != 2 {
		t.Fatalf("unexpected tile grid: %#v", evidence.Tiles)
	}

	left := evidence.Tiles[0][0]
	right := evidence.Tiles[0][1]
	if left.BeforeID != 40 || left.AfterID != 60 {
		t.Fatalf("left tile selected before=%d after=%d, want 40/60", left.BeforeID, left.AfterID)
	}
	if right.BeforeID != 10 || right.AfterID != 60 {
		t.Fatalf("right tile selected before=%d after=%d, want 10/60", right.BeforeID, right.AfterID)
	}
	if len(left.Candidates) != 4 || len(right.Candidates) != 4 {
		t.Fatalf("candidate count = %d/%d, want 4/4", len(left.Candidates), len(right.Candidates))
	}
	if candidateByID(right.Candidates, 40).DepthConflict == 0 {
		t.Fatalf("corrupt nearest before frame has no depth conflict evidence")
	}
	if candidateByID(left.Candidates, 10).DepthConflict == 0 {
		t.Fatalf("corrupt older before frame has no depth conflict evidence")
	}
	if len(evidence.FramePairs) != 2 {
		t.Fatalf("frame pair count = %d, want 2", len(evidence.FramePairs))
	}
	if evidence.FramePairs[0].BeforeID != 10 || evidence.FramePairs[0].AfterID != 60 || evidence.FramePairs[0].TileCount != 1 {
		t.Fatalf("first frame pair = %+v, want 10/60 once", evidence.FramePairs[0])
	}
	if evidence.FramePairs[1].BeforeID != 40 || evidence.FramePairs[1].AfterID != 60 || evidence.FramePairs[1].TileCount != 1 {
		t.Fatalf("second frame pair = %+v, want 40/60 once", evidence.FramePairs[1])
	}
}

func TestAlignRejectsFramesOutsideTimestampWindow(t *testing.T) {
	target := View{Width: 32, Height: 16, K: testIntrinsics(), Pose: identityPoseAt(0)}
	color := ColorFrame{ID: 100, Time: 50 * time.Millisecond, Width: 32, Height: 16, K: testIntrinsics(), Pose: target.Pose}
	frames := []DepthFrame{
		syntheticDepthFrame(1, 5*time.Millisecond, -0.08, -1),
		syntheticDepthFrame(2, 45*time.Millisecond, -0.01, -1),
		syntheticDepthFrame(3, 55*time.Millisecond, 0.01, -1),
	}
	aligner := NewAligner(AlignerConfig{MaxTimeDelta: 10 * time.Millisecond, TileWidth: 16, TileHeight: 16})

	evidence, err := aligner.Align(color, frames, target)
	if err != nil {
		t.Fatalf("Align returned error: %v", err)
	}
	for _, candidates := range evidence.Tiles[0] {
		if len(candidates.Candidates) != 2 {
			t.Fatalf("candidate count = %d, want 2", len(candidates.Candidates))
		}
		for _, candidate := range candidates.Candidates {
			if candidate.FrameID == 1 {
				t.Fatalf("frame outside timestamp window was retained")
			}
		}
	}
}

func TestAlignFailsWhenNoCandidateIsInWindow(t *testing.T) {
	target := View{Width: 32, Height: 16, K: testIntrinsics(), Pose: identityPoseAt(0)}
	color := ColorFrame{ID: 100, Time: 50 * time.Millisecond, Width: 32, Height: 16, K: testIntrinsics(), Pose: target.Pose}
	frames := []DepthFrame{syntheticDepthFrame(1, 5*time.Millisecond, -0.08, -1)}
	aligner := NewAligner(AlignerConfig{MaxTimeDelta: time.Millisecond, TileWidth: 16, TileHeight: 16})

	if _, err := aligner.Align(color, frames, target); err == nil {
		t.Fatal("Align succeeded without a timestamp candidate")
	}
}

func TestAlignTreatsExactTimestampAsAfterCandidate(t *testing.T) {
	target := View{Width: 32, Height: 16, K: testIntrinsics(), Pose: identityPoseAt(0)}
	color := ColorFrame{ID: 100, Time: 50 * time.Millisecond, Width: 32, Height: 16, K: testIntrinsics(), Pose: target.Pose}
	frames := []DepthFrame{syntheticDepthFrame(50, 50*time.Millisecond, 0, -1)}
	aligner := NewAligner(AlignerConfig{MaxTimeDelta: 10 * time.Millisecond, TileWidth: 16, TileHeight: 16})

	evidence, err := aligner.Align(color, frames, target)
	if err != nil {
		t.Fatalf("Align returned error: %v", err)
	}
	tile := evidence.Tiles[0][0]
	if tile.BeforeID != 50 || tile.AfterID != 50 || tile.SelectedID != 50 {
		t.Fatalf("exact timestamp fallback = before %d after %d selected %d", tile.BeforeID, tile.AfterID, tile.SelectedID)
	}
}

func candidateByID(candidates []Candidate, id int) Candidate {
	for _, candidate := range candidates {
		if candidate.FrameID == id {
			return candidate
		}
	}
	return Candidate{}
}
