package av1prefix

import (
	"bytes"
	"os"
	"testing"
)

type fixtureFrame struct {
	temporal []byte
	header   []byte
	groups   [][]byte
}

type fixedFixture struct {
	preamble []byte
	frames   []fixtureFrame
}

func loadFixedFixture(t *testing.T) (*fixedFixture, []byte) {
	t.Helper()
	data, err := os.ReadFile("testdata/base.obu")
	if err != nil {
		t.Fatal(err)
	}
	spans, problems := scanOBUs(data, scanOptions{})
	if len(problems) != 0 {
		t.Fatalf("fixture scan problems: %+v", problems)
	}

	var seq *sequenceInfo
	var refs [numRefFrames]referenceFrame
	var fixture fixedFixture
	var pendingTD []byte
	for _, span := range spans {
		obuBytes := append([]byte(nil), data[span.Offset:span.Offset+span.Size]...)
		switch span.Type {
		case OBUSequenceHeader:
			seq, err = parseSequenceHeader(span.ID, span.payload)
			if err != nil {
				t.Fatal(err)
			}
			if len(fixture.frames) == 0 {
				fixture.preamble = append(fixture.preamble, obuBytes...)
			}
		case OBUTemporalDelimiter:
			if len(fixture.frames) == 0 {
				fixture.preamble = append(fixture.preamble, obuBytes...)
			} else {
				pendingTD = obuBytes
			}
		case OBUFrame:
			frame := splitFrameOBU(t, data, span, seq, &refs)
			frame.temporal = pendingTD
			pendingTD = nil
			fixture.frames = append(fixture.frames, frame)
		default:
			t.Fatalf("unexpected fixture OBU %s", span.Type)
		}
	}
	if len(fixture.frames) != 3 {
		t.Fatalf("got %d fixture frames, want 3", len(fixture.frames))
	}
	return &fixture, data
}

func splitFrameOBU(t *testing.T, data []byte, span *obuSpan, seq *sequenceInfo, refs *[numRefFrames]referenceFrame) fixtureFrame {
	t.Helper()
	h, err := parseFrameHeader(span.payload, seq, refs, span.TemporalID, span.SpatialID)
	if err != nil {
		t.Fatal(err)
	}
	if h.Tiles.Cols*h.Tiles.Rows != 2 || h.Tiles.TileSizeBytes == 0 {
		t.Fatalf("fixture expected two tiles, got %+v", h.Tiles)
	}

	headerPayload := append([]byte(nil), span.payload[:h.HeaderBytes]...)
	if rem := h.HeaderBits & 7; rem == 0 {
		headerPayload = append(headerPayload, 0x80)
	} else {
		headerPayload[h.HeaderBits>>3] |= 1 << (7 - rem)
	}
	frame := fixtureFrame{header: encodeFixtureOBU(OBUFrameHeader, headerPayload)}

	group := parseTileGroup(span.payload[h.HeaderBytes:], h.Tiles, span.PayloadOffset+h.HeaderBytes)
	if !group.Complete || len(group.Tiles) != 2 {
		t.Fatalf("fixture tile group parse failed: %+v", group)
	}
	bits := h.Tiles.ColsLog2 + h.Tiles.RowsLog2
	for _, tile := range group.Tiles {
		groupHeader := packTileRange(tile.Number, tile.Number, bits)
		payload := append([]byte(nil), data[tile.Offset:tile.Offset+tile.Size]...)
		payload = append([]byte{groupHeader}, payload...)
		frame.groups = append(frame.groups, encodeFixtureOBU(OBUTileGroup, payload))
	}

	ref := referenceFrame{
		Valid:         true,
		FrameID:       span.ID,
		OBUID:         span.ID,
		Width:         h.Width,
		Height:        h.Height,
		UpscaledWidth: h.UpscaledWidth,
		RenderWidth:   h.RenderWidth,
		RenderHeight:  h.RenderHeight,
		FrameType:     h.FrameType,
		OrderHint:     h.OrderHint,
	}
	for i := range refs {
		if h.RefreshFlags&(1<<i) != 0 {
			refs[i] = ref
		}
	}
	return frame
}

func packTileRange(start, end, bits int) byte {
	var out byte
	out |= 0x80 // tile_start_and_end_present_flag
	pos := 1
	for _, value := range []int{start, end} {
		for bit := bits - 1; bit >= 0; bit-- {
			if value&(1<<bit) != 0 {
				out |= 1 << (7 - pos)
			}
			pos++
		}
	}
	return out
}

func encodeFixtureOBU(typ OBUType, payload []byte) []byte {
	return append(encodeFixtureOBUHeader(typ, len(payload)), payload...)
}

func encodeFixtureOBUHeader(typ OBUType, size int) []byte {
	out := []byte{byte(typ)<<3 | 0x02}
	for {
		b := byte(size & 0x7f)
		size >>= 7
		if size != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if size == 0 {
			return out
		}
	}
}

func truncatedMetadataOBU() []byte {
	// The declared size is larger than the three bytes available in this
	// slice. The following slice starts with a temporal delimiter, so the
	// scanner can resynchronize at the network boundary.
	out := encodeFixtureOBUHeader(OBUMetadata, 12)
	return append(out, 0x00, 0xff, 0x01)
}

func frameBytes(frame fixtureFrame) []byte {
	var out []byte
	out = append(out, frame.temporal...)
	out = append(out, frame.header...)
	for _, group := range frame.groups {
		out = append(out, group...)
	}
	return out
}

func joinBytes(parts ...[]byte) []byte {
	var out []byte
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func containsBytes(haystack, needle []byte) bool {
	return bytes.Contains(haystack, needle)
}
