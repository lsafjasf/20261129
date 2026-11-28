package crossfeed

import (
	"encoding/binary"
	"io"
	"math"
)

// WAVHeader carries the parameters needed to read/write PCM WAV data.
type WAVHeader struct {
	SampleRate    uint32
	NumChannels   uint16
	BitsPerSample uint16
	NumSamples    uint32 // frames per channel
}

// WriteWAV writes 16-bit little-endian PCM stereo samples (de-interleaved
// left/right buffers of equal length) as a canonical 44-byte-header WAV.
func WriteWAV(w io.Writer, header WAVHeader, left, right []float64) error {
	dataBytes := uint32(len(left) * int(header.NumChannels) * int(header.BitsPerSample) / 8)
	if err := writeWAVHeader(w, header, dataBytes); err != nil {
		return err
	}
	buf := make([]byte, 2)
	for i := range left {
		for _, s := range []float64{left[i], right[i]} {
			v := int(math.Round(clamp(s, -1, 1) * 32767))
			binary.LittleEndian.PutUint16(buf, uint16(v))
			if _, err := w.Write(buf); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeWAVHeader(w io.Writer, h WAVHeader, dataBytes uint32) error {
	byteRate := h.SampleRate * uint32(h.NumChannels) * uint32(h.BitsPerSample) / 8
	blockAlign := h.NumChannels * h.BitsPerSample / 8

	chunks := [][]byte{
		[]byte("RIFF"),
		le32(36 + dataBytes),
		[]byte("WAVE"),
		[]byte("fmt "),
		le32(16),
		le16(1), // PCM
		le16(h.NumChannels),
		le32(h.SampleRate),
		le32(byteRate),
		le16(blockAlign),
		le16(h.BitsPerSample),
		[]byte("data"),
		le32(dataBytes),
	}
	for _, c := range chunks {
		if _, err := w.Write(c); err != nil {
			return err
		}
	}
	return nil
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func le16(v uint16) []byte {
	b := make([]byte, 2)
	binary.LittleEndian.PutUint16(b, v)
	return b
}

func le32(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}
