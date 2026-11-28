package vp9seg

import "testing"

// keyframeHeader builds a profile-0 keyframe uncompressed header.
// writeSeg, if non-nil, appends the segmentation params; otherwise
// segmentation_enabled=0 is written.
func keyframeHeader(width, height, baseQ int, writeSeg func(w *bitWriter)) []byte {
	w := &bitWriter{}
	w.Bits(2, 2)         // frame_marker
	w.Bit(0)             // profile low
	w.Bit(0)             // profile high
	w.Bit(0)             // show_existing_frame
	w.Bit(0)             // frame_type = key
	w.Bit(1)             // show_frame
	w.Bit(0)             // error_resilient_mode
	w.Bits(0x498342, 24) // sync code
	w.Bits(1, 3)         // color_space = BT.601
	w.Bit(0)             // color_range
	w.Bits(uint32(width-1), 16)
	w.Bits(uint32(height-1), 16)
	w.Bit(0)                 // render size same as frame size
	w.Bit(1)                 // refresh_frame_context
	w.Bit(1)                 // frame_parallel_decoding_mode
	w.Bits(0, 2)             // frame_context_idx
	w.Bits(0, 6)             // loop_filter_level
	w.Bits(0, 3)             // loop_filter_sharpness
	w.Bit(0)                 // loop_filter_delta_enabled
	w.Bits(uint32(baseQ), 8) // base_q_idx
	w.Bit(0)                 // delta_q_y_dc not coded
	w.Bit(0)                 // delta_q_uv_dc not coded
	w.Bit(0)                 // delta_q_uv_ac not coded
	if writeSeg != nil {
		writeSeg(w)
	} else {
		w.Bit(0) // segmentation_enabled = 0
	}
	w.Bit(0)      // tile_rows_log2 = 0
	w.Bits(0, 16) // compressed_header_size
	return w.Bytes()
}

// segParamsDelta writes segmentation params in delta mode with the given
// per-segment ALT_Q deltas (nil entry = feature disabled).
func segParamsDelta(qDeltas map[int]int) func(w *bitWriter) {
	return func(w *bitWriter) {
		w.Bit(1) // segmentation_enabled
		w.Bit(1) // segmentation_update_map
		for i := 0; i < 7; i++ {
			w.Bit(0) // tree prob not updated
		}
		w.Bit(0) // segmentation_temporal_update = 0
		w.Bit(1) // segmentation_update_data
		w.Bit(0) // segmentation_abs_or_delta_update = delta
		for seg := 0; seg < 8; seg++ {
			d, ok := qDeltas[seg]
			w.Bit(boolInt(ok)) // SEG_LVL_ALT_Q
			if ok {
				mag := d
				if mag < 0 {
					mag = -mag
				}
				w.Bits(uint32(mag), 8)
				w.Bit(boolInt(d < 0))
			}
			w.Bit(0) // SEG_LVL_ALT_LF
			w.Bit(0) // SEG_LVL_REF_FRAME
			w.Bit(0) // SEG_LVL_SKIP
		}
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestParseKeyframeHeader(t *testing.T) {
	data := keyframeHeader(320, 240, 100, nil)
	h, err := ParseFrameHeader(data, nil, nil)
	if err != nil {
		t.Fatalf("ParseFrameHeader: %v", err)
	}
	if !h.Keyframe() || !h.ShowFrame || h.ErrorResilient {
		t.Fatalf("bad flags: %+v", h)
	}
	if h.Width != 320 || h.Height != 240 {
		t.Fatalf("bad size %dx%d", h.Width, h.Height)
	}
	if h.BaseQIdx != 100 {
		t.Fatalf("bad base q %d", h.BaseQIdx)
	}
	if h.MiCols() != 40 || h.MiRows() != 30 {
		t.Fatalf("bad mi dims %dx%d", h.MiCols(), h.MiRows())
	}
}

func TestParseSegmentationDeltaQP(t *testing.T) {
	data := keyframeHeader(320, 240, 100, segParamsDelta(map[int]int{1: -10, 2: 20}))
	seg := NewSegmentation()
	h, err := ParseFrameHeader(data, nil, seg)
	if err != nil {
		t.Fatalf("ParseFrameHeader: %v", err)
	}
	if !seg.Enabled || !seg.UpdateMap || seg.TemporalUpdate || !seg.UpdateData {
		t.Fatalf("bad seg flags: %+v", seg)
	}
	if seg.AbsDelta {
		t.Fatal("AbsDelta should be false")
	}
	cases := []struct {
		segID, want int
	}{
		{0, 100}, // no feature -> base q
		{1, 90},  // 100 - 10
		{2, 120}, // 100 + 20
		{7, 100},
	}
	for _, c := range cases {
		if got := seg.QIndex(c.segID, h.BaseQIdx); got != c.want {
			t.Errorf("QIndex(%d) = %d, want %d", c.segID, got, c.want)
		}
	}
}

func TestSegmentationQPClamping(t *testing.T) {
	data := keyframeHeader(64, 64, 100, segParamsDelta(map[int]int{1: -200, 2: 200}))
	seg := NewSegmentation()
	if _, err := ParseFrameHeader(data, nil, seg); err != nil {
		t.Fatal(err)
	}
	if got := seg.QIndex(1, 100); got != 0 {
		t.Fatalf("QIndex(1) = %d, want 0", got)
	}
	if got := seg.QIndex(2, 100); got != 255 {
		t.Fatalf("QIndex(2) = %d, want 255", got)
	}
}

func TestSegmentationAbsoluteQP(t *testing.T) {
	absSeg := func(w *bitWriter) {
		w.Bit(1) // enabled
		w.Bit(1) // update_map
		for i := 0; i < 7; i++ {
			w.Bit(0)
		}
		w.Bit(0) // temporal_update
		w.Bit(1) // update_data
		w.Bit(1) // abs_or_delta = absolute
		for seg := 0; seg < 8; seg++ {
			if seg == 3 {
				w.Bit(1)
				w.Bits(30, 8)
				w.Bit(0) // sign ignored value 30
			} else {
				w.Bit(0)
			}
			w.Bit(0)
			w.Bit(0)
			w.Bit(0)
		}
	}
	data := keyframeHeader(64, 64, 100, absSeg)
	seg := NewSegmentation()
	if _, err := ParseFrameHeader(data, nil, seg); err != nil {
		t.Fatal(err)
	}
	if !seg.AbsDelta {
		t.Fatal("AbsDelta should be true")
	}
	if got := seg.QIndex(3, 100); got != 30 {
		t.Fatalf("QIndex(3) = %d, want 30 (absolute)", got)
	}
}
