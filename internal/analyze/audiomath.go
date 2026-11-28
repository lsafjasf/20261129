package analyze

import (
	"fmt"

	"bluraybranch/internal/model"
)

// frameDuration90k returns the PTS duration of one compressed audio frame in
// 90 kHz ticks. Blu-ray audio is 48 kHz-family, and frameDuration is
// SamplesPerFrame * 90000 / SampleRateHz. The division is exact for every
// standard codec/rate combination on disc.
func frameDuration90k(s model.AudioStream) (int64, error) {
	if s.SampleRateHz <= 0 || s.SamplesPerFrame <= 0 {
		return 0, fmt.Errorf("stream pid %d (%s): samplesPerFrame/sampleRateHz must be positive", s.PID, s.Codec)
	}
	num := int64(s.SamplesPerFrame) * int64(model.Ticks90k)
	if num%int64(s.SampleRateHz) != 0 {
		return 0, fmt.Errorf("stream pid %d (%s): frame duration is not an integer 90kHz value", s.PID, s.Codec)
	}
	return num / int64(s.SampleRateHz), nil
}

// frameTiming holds the audio-frame geometry for one stream inside one clip.
type frameTiming struct {
	stream        model.AudioStream
	frameDuration int64
}

func newFrameTiming(s model.AudioStream) (frameTiming, error) {
	// LPCM: no frame granularity, frame-based checks do not apply.
	if s.SamplesPerFrame == 0 {
		if s.PrerollFrames != 0 {
			return frameTiming{}, fmt.Errorf("lpcm stream pid %d cannot declare preroll frames", s.PID)
		}
		return frameTiming{stream: s}, nil
	}
	d, err := frameDuration90k(s)
	if err != nil {
		return frameTiming{}, err
	}
	t := frameTiming{stream: s, frameDuration: d}
	if s.FirstFramePTS < 0 {
		return frameTiming{}, fmt.Errorf("stream pid %d: negative firstFramePTS", s.PID)
	}
	if s.LastFrameEndPTS < s.FirstFramePTS {
		return frameTiming{}, fmt.Errorf("stream pid %d: lastFrameEndPTS before firstFramePTS", s.PID)
	}
	return t, nil
}

func (t frameTiming) framed() bool { return t.frameDuration > 0 }

// frameIndex returns the index of the frame whose PTS range contains pts.
func (t frameTiming) frameIndex(pts int64) int64 {
	return (t.alignedStartPTS(pts) - t.stream.FirstFramePTS) / t.frameDuration
}

// frameStartPTS returns the PTS at which frame idx starts.
func (t frameTiming) frameStartPTS(idx int64) int64 {
	return t.stream.FirstFramePTS + idx*t.frameDuration
}

// subFrameResidual is the distance from pts to the next earlier frame
// boundary. A value of 0 means pts is frame aligned.
func (t frameTiming) subFrameResidual(pts int64) int64 {
	if !t.framed() {
		return 0
	}
	return (pts - t.stream.FirstFramePTS) % t.frameDuration
}

// alignedStartPTS rounds pts down to the frame boundary preceding it.
func (t frameTiming) alignedStartPTS(pts int64) int64 {
	return pts - t.subFrameResidual(pts)
}

// prerollDuration converts the decoder priming requirement into PTS ticks.
func (t frameTiming) prerollDuration() int64 {
	if !t.framed() {
		return 0
	}
	return int64(t.stream.PrerollFrames) * t.frameDuration
}

// ms converts a 90 kHz duration into milliseconds for reporting.
func ms(ticks90k int64) float64 {
	return float64(ticks90k) * 1000.0 / float64(model.Ticks90k)
}
