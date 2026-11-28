package dnxprobe

import (
	"fmt"
	"math"
)

// SurfaceFormat selects the compositor surface included in the peak estimate.
type SurfaceFormat string

const (
	SurfaceNative SurfaceFormat = "native"
	SurfaceRGBA8  SurfaceFormat = "rgba8"
	SurfaceRGBA16 SurfaceFormat = "rgba16f"
)

// EstimateConfig describes the pipeline that will consume decoded frames.
// Zero values select conservative defaults.
type EstimateConfig struct {
	Workers       int           `json:"workers"`
	QueuedFrames  int           `json:"queued_frames"`
	Surface       SurfaceFormat `json:"surface"`
	Alignment     int           `json:"alignment"`
	SafetyPercent int           `json:"safety_percent"`
	FixedOverhead uint64        `json:"fixed_overhead_per_worker"`
}

func DefaultEstimateConfig() EstimateConfig {
	return EstimateConfig{
		Workers:       1,
		QueuedFrames:  0,
		Surface:       SurfaceNative,
		Alignment:     256,
		SafetyPercent: 25,
		FixedOverhead: 16 << 20,
	}
}

type PlaneEstimate struct {
	Name   string `json:"name"`
	Width  uint64 `json:"width"`
	Height uint64 `json:"height"`
	Stride uint64 `json:"stride"`
	Bytes  uint64 `json:"bytes"`
}

// ResourceEstimate accounts for planar output, decoder-private storage, input
// packets, queued frames, an optional compositor surface, and a safety margin.
// It deliberately rounds strides and rows upward rather than guessing tightly.
type ResourceEstimate struct {
	Workers                 int             `json:"workers"`
	QueuedFrames            int             `json:"queued_frames"`
	Surface                 SurfaceFormat   `json:"surface"`
	Alignment               int             `json:"alignment"`
	SafetyPercent           int             `json:"safety_percent"`
	FixedOverheadPerWorker  uint64          `json:"fixed_overhead_per_worker"`
	BytesPerSample          int             `json:"bytes_per_sample"`
	Planes                  []PlaneEstimate `json:"planes"`
	NativeFrameBytes        uint64          `json:"native_frame_bytes"`
	RGBA8FrameBytes         uint64          `json:"rgba8_frame_bytes"`
	RGBA16FFrameBytes       uint64          `json:"rgba16f_frame_bytes"`
	SurfaceFrameBytes       uint64          `json:"surface_frame_bytes"`
	MaxCompressedFrameBytes uint64          `json:"max_compressed_frame_bytes"`
	DecoderWorkerBytes      uint64          `json:"decoder_worker_bytes"`
	QueuedBytes             uint64          `json:"queued_bytes"`
	UnroundedSafePeakBytes  uint64          `json:"unrounded_safe_peak_bytes"`
	SafePeakBytes           uint64          `json:"safe_peak_bytes"`
	SafePeakGiB             float64         `json:"safe_peak_gib"`
}

// EstimateResources produces a conservative decode-memory plan for one
// verified StreamInfo. It rejects overflow and implausible dimensions.
func EstimateResources(info StreamInfo, cfg EstimateConfig) (ResourceEstimate, error) {
	var out ResourceEstimate
	cfg = withEstimateDefaults(cfg)
	if err := validateEstimateConfig(cfg); err != nil {
		return out, err
	}
	if info.Width < 1 || info.Width > maxDimension || info.Height < 1 || info.Height > maxDimension {
		return out, fmt.Errorf("invalid frame geometry %dx%d", info.Width, info.Height)
	}
	if info.BitDepth != 8 && info.BitDepth != 10 && info.BitDepth != 12 {
		return out, fmt.Errorf("unsupported bit depth %d for resource estimate", info.BitDepth)
	}
	if !info.ChromaSampling.Valid() {
		return out, fmt.Errorf("unsupported chroma sampling %q", info.ChromaSampling)
	}

	out.Workers = cfg.Workers
	out.QueuedFrames = cfg.QueuedFrames
	out.Surface = cfg.Surface
	out.Alignment = cfg.Alignment
	out.SafetyPercent = cfg.SafetyPercent
	out.FixedOverheadPerWorker = cfg.FixedOverhead
	out.MaxCompressedFrameBytes = info.MaxCompressedFrame
	out.BytesPerSample = 1
	if info.BitDepth > 8 {
		out.BytesPerSample = 2
	}

	hs, vs := chromaDivisors(info.ChromaSampling)
	width := uint64(info.Width)
	height := uint64(info.Height)
	chromaWidth := ceilDiv(width, hs)
	chromaHeight := ceilDiv(height, vs)
	bytesPerSample := uint64(out.BytesPerSample)

	planes := []struct {
		name   string
		width  uint64
		height uint64
	}{
		{"Y", width, height},
		{"Cb", chromaWidth, chromaHeight},
		{"Cr", chromaWidth, chromaHeight},
	}
	if info.Alpha {
		planes = append(planes, struct {
			name   string
			width  uint64
			height uint64
		}{"A", width, height})
	}

	var native uint64
	for _, p := range planes {
		stride, err := alignedStride(p.width, bytesPerSample, uint64(cfg.Alignment))
		if err != nil {
			return out, err
		}
		rows, err := alignUp(p.height, 16)
		if err != nil {
			return out, err
		}
		size, err := checkedMul(stride, rows)
		if err != nil {
			return out, err
		}
		native, err = checkedAdd(native, size)
		if err != nil {
			return out, err
		}
		out.Planes = append(out.Planes, PlaneEstimate{
			Name: p.name, Width: p.width, Height: p.height, Stride: stride, Bytes: size,
		})
	}
	out.NativeFrameBytes = native

	var err error
	out.RGBA8FrameBytes, err = packedSurfaceBytes(width, height, 4, uint64(cfg.Alignment))
	if err != nil {
		return out, err
	}
	out.RGBA16FFrameBytes, err = packedSurfaceBytes(width, height, 8, uint64(cfg.Alignment))
	if err != nil {
		return out, err
	}
	switch cfg.Surface {
	case SurfaceNative:
		out.SurfaceFrameBytes = native
	case SurfaceRGBA8:
		out.SurfaceFrameBytes = out.RGBA8FrameBytes
	case SurfaceRGBA16:
		out.SurfaceFrameBytes = out.RGBA16FFrameBytes
	}

	// Two native surfaces per worker cover the decoder's current output and a
	// private/reference copy. Fixed overhead covers tables, VLC state, and
	// allocator granularity.
	doubleNative, err := checkedMul(native, 2)
	if err != nil {
		return out, err
	}
	worker, err := checkedAdd(doubleNative, out.MaxCompressedFrameBytes)
	if err != nil {
		return out, err
	}
	worker, err = checkedAdd(worker, cfg.FixedOverhead)
	if err != nil {
		return out, err
	}
	out.DecoderWorkerBytes = worker

	workers := uint64(cfg.Workers)
	raw, err := checkedMul(worker, workers)
	if err != nil {
		return out, err
	}
	if cfg.Surface != SurfaceNative {
		surfaceWorkers, err := checkedMul(out.SurfaceFrameBytes, workers)
		if err != nil {
			return out, err
		}
		raw, err = checkedAdd(raw, surfaceWorkers)
		if err != nil {
			return out, err
		}
	}
	if cfg.QueuedFrames > 0 {
		perQueued := native
		if cfg.Surface != SurfaceNative {
			perQueued, err = checkedAdd(perQueued, out.SurfaceFrameBytes)
			if err != nil {
				return out, err
			}
		}
		queued, err := checkedMul(perQueued, uint64(cfg.QueuedFrames))
		if err != nil {
			return out, err
		}
		out.QueuedBytes = queued
		raw, err = checkedAdd(raw, queued)
		if err != nil {
			return out, err
		}
	}

	out.UnroundedSafePeakBytes = raw
	safe, err := applyPercent(raw, cfg.SafetyPercent)
	if err != nil {
		return out, err
	}
	out.SafePeakBytes = safe
	out.SafePeakGiB = float64(safe) / (1 << 30)
	return out, nil
}

func withEstimateDefaults(cfg EstimateConfig) EstimateConfig {
	if cfg.Workers == 0 {
		cfg.Workers = 1
	}
	if cfg.Surface == "" {
		cfg.Surface = SurfaceNative
	}
	if cfg.Alignment == 0 {
		cfg.Alignment = 256
	}
	if cfg.SafetyPercent == 0 {
		cfg.SafetyPercent = 25
	}
	if cfg.FixedOverhead == 0 {
		cfg.FixedOverhead = 16 << 20
	}
	return cfg
}

func validateEstimateConfig(cfg EstimateConfig) error {
	if cfg.Workers < 1 {
		return fmt.Errorf("workers must be at least 1")
	}
	if cfg.QueuedFrames < 0 {
		return fmt.Errorf("queued frames cannot be negative")
	}
	switch cfg.Surface {
	case SurfaceNative, SurfaceRGBA8, SurfaceRGBA16:
	default:
		return fmt.Errorf("unknown surface format %q", cfg.Surface)
	}
	if cfg.Alignment < 1 || cfg.Alignment > 1<<20 || cfg.Alignment&(cfg.Alignment-1) != 0 {
		return fmt.Errorf("alignment must be a power of two between 1 and 1048576")
	}
	if cfg.SafetyPercent < 1 || cfg.SafetyPercent > 1000 {
		return fmt.Errorf("safety percent must be between 1 and 1000")
	}
	return nil
}

func chromaDivisors(c ChromaSampling) (uint64, uint64) {
	switch c {
	case Chroma420:
		return 2, 2
	case Chroma422:
		return 2, 1
	default:
		return 1, 1
	}
}

func packedSurfaceBytes(width, height, components, alignment uint64) (uint64, error) {
	stride, err := alignedStride(width, components, alignment)
	if err != nil {
		return 0, err
	}
	rows, err := alignUp(height, 16)
	if err != nil {
		return 0, err
	}
	return checkedMul(stride, rows)
}

func alignedStride(width, bytesPerSample, alignment uint64) (uint64, error) {
	size, err := checkedMul(width, bytesPerSample)
	if err != nil {
		return 0, err
	}
	return alignUp(size, alignment)
}

func alignUp(v, alignment uint64) (uint64, error) {
	if alignment == 0 {
		return 0, fmt.Errorf("zero alignment")
	}
	rem := v % alignment
	if rem == 0 {
		return v, nil
	}
	return checkedAdd(v, alignment-rem)
}

func ceilDiv(a, b uint64) uint64 {
	if b == 0 {
		return 0
	}
	return (a + b - 1) / b
}

func checkedAdd(a, b uint64) (uint64, error) {
	if math.MaxUint64-a < b {
		return 0, fmt.Errorf("resource estimate overflows uint64")
	}
	return a + b, nil
}

func checkedMul(a, b uint64) (uint64, error) {
	if a != 0 && b > math.MaxUint64/a {
		return 0, fmt.Errorf("resource estimate overflows uint64")
	}
	return a * b, nil
}

func applyPercent(v uint64, percent int) (uint64, error) {
	factor := uint64(100 + percent)
	scaled, err := checkedMul(v, factor)
	if err != nil {
		return 0, err
	}
	rounded, err := checkedAdd(scaled, 99)
	if err != nil {
		return 0, err
	}
	return rounded / 100, nil
}
