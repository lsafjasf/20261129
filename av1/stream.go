package av1

import (
	"bytes"
	"fmt"
)

type Sample struct {
	Index int    `json:"index"`
	PTS   uint64 `json:"pts"`
	Data  []byte `json:"-"`
	OBUs  []OBU  `json:"obus"`
}

type Diagnostic struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Frame    *int   `json:"frame,omitempty"`
	Message  string `json:"message"`
}

type Stream struct {
	Format      string          `json:"format"`
	ByteLength  int             `json:"byte_length"`
	Sequence    *SequenceHeader `json:"sequence_header"`
	Samples     []Sample        `json:"samples"`
	Frames      []*FrameHeader  `json:"frames"`
	Displays    []int           `json:"display_frames"`
	Diagnostics []Diagnostic    `json:"diagnostics"`
	IVFHeader   []byte          `json:"-"`
	Raw         []byte          `json:"-"`
}

func ParseStream(data []byte) (*Stream, error) {
	stream := &Stream{ByteLength: len(data), Raw: data}
	if bytes.HasPrefix(data, []byte("DKIF")) {
		ivf, err := ParseIVF(data)
		if err != nil {
			return nil, err
		}
		stream.Format = "ivf"
		stream.IVFHeader = append([]byte(nil), data[:32]...)
		for _, frame := range ivf.Frames {
			stream.Samples = append(stream.Samples, Sample{
				Index: frame.Index,
				PTS:   frame.PTS,
				Data:  frame.Data,
			})
		}
	} else if len(data) >= 8 && string(data[4:8]) == "ftyp" {
		mp4Frames, err := ParseMP4Samples(data)
		if err != nil {
			return nil, err
		}
		stream.Format = "mp4"
		for _, frame := range mp4Frames {
			stream.Samples = append(stream.Samples, Sample{
				Index: frame.Index,
				PTS:   frame.PTS,
				Data:  frame.Data,
			})
		}
	} else {
		stream.Format = "obu"
		stream.Samples = []Sample{{Index: 0, Data: data}}
	}
	if err := stream.parseSamples(); err != nil {
		return nil, err
	}
	stream.validate()
	return stream, nil
}

func (s *Stream) parseSamples() error {
	var refs [8]RefFrame
	obuIndex := 0
	frameIndex := 0
	for sampleIndex := range s.Samples {
		sample := &s.Samples[sampleIndex]
		obus, err := ParseOBUs(sample.Data)
		if err != nil {
			return fmt.Errorf("sample %d: %w", sampleIndex, err)
		}
		sample.OBUs = obus
		for i := range sample.OBUs {
			obu := &sample.OBUs[i]
			obuIndex++
			switch obu.Type {
			case OBUSequenceHeader:
				seq, err := ParseSequenceHeader(obu.Payload)
				if err != nil {
					return fmt.Errorf("sample %d OBU %d sequence header: %w", sampleIndex, i, err)
				}
				s.Sequence = seq
			case OBUFrameHeader, OBUFrame:
				if s.Sequence == nil {
					return fmt.Errorf("frame header before sequence header")
				}
				if obu.Type == OBUFrame && !s.Sequence.ReducedStillPicture {
					if len(obu.Payload) == 0 {
						return fmt.Errorf("empty frame OBU")
					}
				}
				hdr, err := parseFrameHeader(obu.Payload, s.Sequence, &refs, obu, frameIndex)
				if err != nil {
					return fmt.Errorf("sample %d OBU %d frame header: %w", sampleIndex, i, err)
				}
				if obu.Type == OBUFrame && hdr.ShowExistingFrame {
					return fmt.Errorf("sample %d OBU %d: frame OBU cannot use show_existing_frame", sampleIndex, i)
				}
				hdr.SampleIndex = sampleIndex
				hdr.OBUIndex = obuIndex
				hdr.OBU = obu
				if obu.Type != OBUFrame && hdr.ShowExistingFrame {
					hdr.FrameType = refs[hdr.ExistingFrameIdx].FrameType
				}
				s.Frames = append(s.Frames, hdr)
				if hdr.Displayed() {
					s.Displays = append(s.Displays, len(s.Frames)-1)
				}
				if !hdr.ShowExistingFrame {
					updateReferences(&refs, hdr)
				}
				frameIndex++
			}
		}
	}
	if s.Sequence == nil {
		return fmt.Errorf("no sequence header found")
	}
	return nil
}

func updateReferences(refs *[8]RefFrame, hdr *FrameHeader) {
	ref := RefFrame{
		Valid:        true,
		Index:        hdr.Index,
		FrameType:    hdr.FrameType,
		FrameOffset:  hdr.FrameOffset,
		Width:        hdr.Width,
		Height:       hdr.Height,
		RenderWidth:  hdr.RenderWidth,
		RenderHeight: hdr.RenderHeight,
		FilmGrain:    hdr.FilmGrain.clone(),
		GMV:          hdr.GMV,
		SegmentQ:     hdr.SegmentQ,
	}
	if hdr.RefreshFrameFlags == 0xff {
		for i := range refs {
			refs[i] = ref
		}
		return
	}
	for i := range refs {
		if hdr.RefreshFrameFlags&(1<<i) != 0 {
			refs[i] = ref
		}
	}
}

func (s *Stream) validate() {
	if s.Sequence != nil && !s.Sequence.FilmGrainParamsPresent {
		s.Diagnostics = append(s.Diagnostics, Diagnostic{
			Severity: "warning",
			Code:     "sequence_grain_disabled",
			Message:  "sequence_header.film_grain_params_present=0; frame-level grain syntax cannot be present",
		})
	}
	for _, idx := range s.Displays {
		hdr := s.Frames[idx]
		if hdr.FilmGrain == nil || !hdr.FilmGrain.Apply {
			continue
		}
		if hdr.GrainSourceFrame == nil {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{
				Severity: "error",
				Code:     "grain_source_unbound",
				Frame:    intPtr(hdr.Index),
				Message:  "apply_grain=1 but the parameters are not bound to a coded frame",
			})
		}
		if hdr.FilmGrain.Update && hdr.FilmGrain.NumYPoints == 0 &&
			!hdr.FilmGrain.ChromaScalingFromLuma && hdr.FilmGrain.NumUVPoints == [2]int{} {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{
				Severity: "warning",
				Code:     "grain_has_no_points",
				Frame:    intPtr(hdr.Index),
				Message:  "apply_grain=1 but all scaling point counts are zero",
			})
		}
	}
}

func (s *Stream) DisplayedFrames() []*FrameHeader {
	out := make([]*FrameHeader, 0, len(s.Displays))
	for _, idx := range s.Displays {
		out = append(out, s.Frames[idx])
	}
	return out
}

func intPtr(v int) *int {
	return &v
}
