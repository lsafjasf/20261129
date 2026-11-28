package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"vp9superframe"
)

type indexReport struct {
	Marker     byte     `json:"marker"`
	Frames     int      `json:"frames"`
	SizeBytes  int      `json:"size_bytes"`
	Offset     int      `json:"offset"`
	End        int      `json:"end"`
	FrameSizes []uint32 `json:"frame_sizes"`
}

type frameReport struct {
	Index             int  `json:"index"`
	Offset            int  `json:"offset"`
	Size              int  `json:"size"`
	Profile           int  `json:"profile"`
	ShowExistingFrame bool `json:"show_existing_frame"`
	KeyFrame          bool `json:"key_frame"`
	ShowFrame         bool `json:"show_frame"`
	ErrorResilient    bool `json:"error_resilient"`
	Visible           bool `json:"visible"`
}

type truncationReport struct {
	FrameIndex int    `json:"frame_index"`
	Offset     int    `json:"offset"`
	Declared   uint64 `json:"declared_bytes"`
	Available  uint64 `json:"available_bytes"`
	Missing    uint64 `json:"missing_bytes"`
}

type lastFrameReport struct {
	Index   int  `json:"index"`
	Offset  int  `json:"offset"`
	Size    int  `json:"size"`
	Visible bool `json:"visible"`
}

type report struct {
	PayloadBytes     int               `json:"payload_bytes"`
	Index            *indexReport      `json:"index,omitempty"`
	Frames           []frameReport     `json:"frames"`
	DeclaredBytes    uint64            `json:"declared_bytes"`
	ConsumedBytes    uint64            `json:"consumed_bytes"`
	PayloadEnd       int               `json:"payload_end"`
	Truncated        bool              `json:"truncated"`
	Truncation       *truncationReport `json:"truncation,omitempty"`
	SurplusOffset    int               `json:"surplus_offset,omitempty"`
	SurplusBytes     int               `json:"surplus_bytes,omitempty"`
	LastFrame        *lastFrameReport  `json:"last_frame,omitempty"`
	LastVisibleFrame *lastFrameReport  `json:"last_visible_frame,omitempty"`
	Error            string            `json:"error,omitempty"`
}

func main() {
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: vp9superframe <payload.bin|->")
		os.Exit(1)
	}

	data, err := readInput(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	parsed, parseErr := vp9superframe.Parse(data)
	out := buildReport(len(data), parsed, parseErr)
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	switch {
	case parseErr == nil:
	case errors.Is(parseErr, vp9superframe.ErrTruncated),
		errors.Is(parseErr, vp9superframe.ErrUnexpectedPayload):
		os.Exit(2)
	default:
		os.Exit(1)
	}
}

func readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func buildReport(payloadBytes int, parsed vp9superframe.Superframe, parseErr error) report {
	out := report{
		PayloadBytes:  payloadBytes,
		Frames:        make([]frameReport, len(parsed.Frames)),
		DeclaredBytes: parsed.DeclaredBytes,
		ConsumedBytes: parsed.ConsumedBytes,
		PayloadEnd:    parsed.PayloadEnd,
		Truncated:     parsed.Truncated,
		SurplusOffset: parsed.SurplusOffset,
		SurplusBytes:  parsed.SurplusBytes,
	}
	if parseErr != nil {
		out.Error = parseErr.Error()
	}
	if parsed.Index.Frames > 0 {
		out.Index = &indexReport{
			Marker:     parsed.Index.Marker,
			Frames:     parsed.Index.Frames,
			SizeBytes:  parsed.Index.SizeBytes,
			Offset:     parsed.Index.Offset,
			End:        parsed.Index.End,
			FrameSizes: parsed.Index.FrameSizes,
		}
	}
	for frameIndex, frame := range parsed.Frames {
		out.Frames[frameIndex] = frameReport{
			Index:             frameIndex,
			Offset:            frame.Offset,
			Size:              frame.Size,
			Profile:           frame.Header.Profile,
			ShowExistingFrame: frame.Header.ShowExistingFrame,
			KeyFrame:          frame.Header.KeyFrame,
			ShowFrame:         frame.Header.ShowFrame,
			ErrorResilient:    frame.Header.ErrorResilient,
			Visible:           frame.Header.Visible,
		}
	}
	if parsed.Truncated {
		out.Truncation = &truncationReport{
			FrameIndex: parsed.Truncation.FrameIndex,
			Offset:     parsed.Truncation.Offset,
			Declared:   parsed.Truncation.Declared,
			Available:  parsed.Truncation.Available,
			Missing:    parsed.Truncation.Missing,
		}
	}
	if frame, ok := parsed.LastFrame(); ok {
		out.LastFrame = &lastFrameReport{
			Index:   len(parsed.Frames) - 1,
			Offset:  frame.Offset,
			Size:    frame.Size,
			Visible: frame.Header.Visible,
		}
	}
	if frame, ok := parsed.LastVisibleFrame(); ok {
		out.LastVisibleFrame = &lastFrameReport{
			Offset:  frame.Offset,
			Size:    frame.Size,
			Visible: frame.Header.Visible,
		}
		for frameIndex := range parsed.Frames {
			if parsed.Frames[frameIndex].Offset == frame.Offset {
				out.LastVisibleFrame.Index = frameIndex
				break
			}
		}
	}
	return out
}
