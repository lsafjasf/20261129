package temporalalign

import "testing"

func TestSplatReprojectsLateralPose(t *testing.T) {
	k := [9]float64{100, 0, 32, 0, 100, 16, 0, 0, 1}
	frame := DepthFrame{
		ID:     1,
		Width:  64,
		Height: 32,
		K:      k,
		Pose:   identityPoseAt(0.1),
		Depth:  make([]float32, 64*32),
	}
	for index := range frame.Depth {
		frame.Depth[index] = 2
	}
	target := View{Width: 64, Height: 32, K: k, Pose: identityPoseAt(0)}
	buffer := newRenderBuffer(target.Width, target.Height)
	buffer.splat(frame, target)

	if !buffer.depths[16*64+27].available {
		t.Fatalf("expected shifted source pixel to land at target x=27")
	}
	if buffer.depths[16*64+27].depth < 1.99 || buffer.depths[16*64+27].depth > 2.01 {
		t.Fatalf("reprojected depth = %v, want about 2", buffer.depths[16*64+27].depth)
	}
	if got := buffer.depths[16*64+27].sourceID; got != 1 {
		t.Fatalf("reprojected source id = %d, want 1", got)
	}
}
