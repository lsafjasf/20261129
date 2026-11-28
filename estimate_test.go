package dnxprobe

import "testing"

func TestEstimateResourcesUsesSignaledFormat(t *testing.T) {
	info := StreamInfo{
		Width:              1920,
		Height:             1080,
		BitDepth:           10,
		ChromaSampling:     Chroma422,
		MaxCompressedFrame: 917504,
	}
	got, err := EstimateResources(info, EstimateConfig{
		Workers:       2,
		QueuedFrames:  1,
		Surface:       SurfaceRGBA16,
		Alignment:     256,
		SafetyPercent: 25,
		FixedOverhead: 16 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.BytesPerSample != 2 {
		t.Fatalf("bytes per sample = %d, want 2", got.BytesPerSample)
	}
	if got.NativeFrameBytes != 8634368 {
		t.Fatalf("native frame bytes = %d, want 8634368", got.NativeFrameBytes)
	}
	if got.RGBA8FrameBytes != 8355840 {
		t.Fatalf("RGBA8 frame bytes = %d, want 8355840", got.RGBA8FrameBytes)
	}
	if got.RGBA16FFrameBytes != 16711680 {
		t.Fatalf("RGBA16F frame bytes = %d, want 16711680", got.RGBA16FFrameBytes)
	}
	if got.SurfaceFrameBytes != got.RGBA16FFrameBytes {
		t.Fatalf("surface bytes = %d, want RGBA16F", got.SurfaceFrameBytes)
	}
	if got.SafePeakBytes <= got.UnroundedSafePeakBytes {
		t.Fatalf("safety margin was not applied: %+v", got)
	}
}

func TestEstimateResourcesCountsAlphaFullResolution(t *testing.T) {
	base := StreamInfo{
		Width:              3840,
		Height:             2160,
		BitDepth:           12,
		ChromaSampling:     Chroma444,
		MaxCompressedFrame: 1835008,
	}
	without, err := EstimateResources(base, DefaultEstimateConfig())
	if err != nil {
		t.Fatal(err)
	}
	withAlpha := base
	withAlpha.Alpha = true
	with, err := EstimateResources(withAlpha, DefaultEstimateConfig())
	if err != nil {
		t.Fatal(err)
	}
	alphaPlane := with.NativeFrameBytes - without.NativeFrameBytes
	want := uint64(3840 * 2 * 2160)
	if alphaPlane != want {
		t.Fatalf("alpha plane bytes = %d, want %d", alphaPlane, want)
	}
	if with.SafePeakBytes <= without.SafePeakBytes {
		t.Fatal("alpha did not increase the resource estimate")
	}
}

func TestEstimateResourcesRejectsUnknownFormatAndOverflow(t *testing.T) {
	if _, err := EstimateResources(StreamInfo{
		Width: 1920, Height: 1080, BitDepth: 9, ChromaSampling: Chroma422,
	}, DefaultEstimateConfig()); err == nil {
		t.Fatal("expected unsupported bit depth error")
	}
	if _, err := EstimateResources(StreamInfo{
		Width: 1920, Height: 1080, BitDepth: 10, ChromaSampling: "4:1:1",
	}, DefaultEstimateConfig()); err == nil {
		t.Fatal("expected unsupported chroma error")
	}
	if _, err := EstimateResources(StreamInfo{
		Width: 1920, Height: 1080, BitDepth: 10, ChromaSampling: Chroma422,
	}, EstimateConfig{Workers: -1}); err == nil {
		t.Fatal("expected invalid worker count error")
	}
}
