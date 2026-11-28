package vp9seg

import "testing"

// interHeader builds a profile-0 inter frame uncompressed header with an
// explicit frame size (no found_ref).
func interHeader(width, height, baseQ int, errorResilient bool, refreshFlags uint8, writeSeg func(w *bitWriter)) []byte {
	w := &bitWriter{}
	w.Bits(2, 2) // frame_marker
	w.Bit(0)     // profile low
	w.Bit(0)     // profile high
	w.Bit(0)     // show_existing_frame
	w.Bit(1)     // frame_type = inter
	w.Bit(1)     // show_frame
	w.Bit(boolInt(errorResilient))
	if !errorResilient {
		w.Bits(0, 2) // reset_frame_context
	}
	w.Bits(uint32(refreshFlags), 8)
	for i := 0; i < 3; i++ {
		w.Bits(0, 3) // ref_frame_idx
		w.Bit(0)     // ref_frame_sign_bias
	}
	w.Bits(0, 3) // no found_ref -> explicit size
	w.Bits(uint32(width-1), 16)
	w.Bits(uint32(height-1), 16)
	w.Bit(0) // render size same
	w.Bit(0) // allow_high_precision_mv
	w.Bit(1) // interp filter switchable
	if !errorResilient {
		w.Bit(1) // refresh_frame_context
		w.Bit(1) // frame_parallel_decoding_mode
	}
	w.Bits(0, 2) // frame_context_idx
	w.Bits(0, 6) // loop_filter_level
	w.Bits(0, 3) // loop_filter_sharpness
	w.Bit(0)     // loop_filter_delta_enabled
	w.Bits(uint32(baseQ), 8)
	w.Bit(0) // delta_q_y_dc
	w.Bit(0) // delta_q_uv_dc
	w.Bit(0) // delta_q_uv_ac
	if writeSeg != nil {
		writeSeg(w)
	} else {
		w.Bit(0) // segmentation_enabled = 0
	}
	w.Bit(0)      // tile_rows_log2
	w.Bits(0, 16) // compressed_header_size
	return w.Bytes()
}

// segReuseMap writes segmentation params that keep previous feature data and
// reuse the previous segmentation map (update_map=0).
func segReuseMap(w *bitWriter) {
	w.Bit(1) // enabled
	w.Bit(0) // update_map = 0
	w.Bit(0) // update_data = 0
}

// segKeepFeaturesUpdateMap writes params with update_map=1 (tree-coded,
// uniform probs) and update_data=0.
func segKeepFeaturesUpdateMap(w *bitWriter) {
	w.Bit(1) // enabled
	w.Bit(1) // update_map
	for i := 0; i < 7; i++ {
		w.Bit(1) // update tree prob
		w.Bits(128, 8)
	}
	w.Bit(0) // temporal_update = 0
	w.Bit(0) // update_data = 0
}

// encodeSegmentIDs produces a bool-coded chunk holding the given segment
// IDs, tree-coded with uniform (128) probabilities.
func encodeSegmentIDs(ids []int) []byte {
	enc := newBoolEncoder()
	enc.Bool(0, 128) // marker
	for _, id := range ids {
		for b := 2; b >= 0; b-- {
			enc.Bool((id>>b)&1, 128)
		}
	}
	return enc.Bytes()
}

// decodeAll reads segment IDs for the whole frame from bd.
func decodeAll(f *Frame, bd *BoolDecoder) {
	for r := 0; r < f.miRows; r++ {
		for c := 0; c < f.miCols; c++ {
			f.ReadSegmentID(bd, r, c)
		}
	}
}

func TestFeaturePersistenceAcrossFrames(t *testing.T) {
	tr := NewTracker()
	// Keyframe establishes delta QP for segment 1.
	f1, err := tr.ParseFrame(keyframeHeader(64, 64, 100, segParamsDelta(map[int]int{1: -10})))
	if err != nil {
		t.Fatal(err)
	}
	f1.EndFrame()
	// Inter frame keeps feature data (update_data=0).
	f2, err := tr.ParseFrame(interHeader(64, 64, 120, false, 0xFF, segKeepFeaturesUpdateMap))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Seg.UpdateData {
		t.Fatal("update_data should be 0")
	}
	if got := tr.Seg.QIndex(1, f2.Header.BaseQIdx); got != 110 {
		t.Fatalf("persisted feature: QIndex(1) = %d, want 110", got)
	}
}

func TestKeyframeResetsFeatures(t *testing.T) {
	tr := NewTracker()
	f1, err := tr.ParseFrame(keyframeHeader(64, 64, 100, segParamsDelta(map[int]int{1: -10})))
	if err != nil {
		t.Fatal(err)
	}
	f1.EndFrame()
	// A new keyframe with segmentation disabled resets the feature data.
	f2, err := tr.ParseFrame(keyframeHeader(64, 64, 100, nil))
	if err != nil {
		t.Fatal(err)
	}
	f2.EndFrame()
	if tr.Seg.FeatureEnabled[1][SegLvlAltQ] {
		t.Fatal("keyframe must reset segment features")
	}
	if got := tr.Seg.QIndex(1, 100); got != 100 {
		t.Fatalf("QIndex(1) = %d, want base 100 after reset", got)
	}
}

func TestMapReuseAndInvalidation(t *testing.T) {
	tr := NewTracker()
	miCols, miRows := 8, 8 // 64x64
	n := miCols * miRows
	ids := make([]int, n)
	for i := range ids {
		ids[i] = i % 4
	}
	// Frame 1: keyframe, explicit map update.
	f1, err := tr.ParseFrame(keyframeHeader(64, 64, 100, segKeepFeaturesUpdateMap))
	if err != nil {
		t.Fatal(err)
	}
	bd, err := NewBoolDecoder(encodeSegmentIDs(ids))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f1, bd)
	f1.EndFrame()
	for i, want := range ids {
		if got := int(f1.SegmentMap()[i]); got != want {
			t.Fatalf("frame1 map[%d] = %d, want %d", i, got, want)
		}
	}

	// Frame 2: same size, update_map=0 -> previous labels reused.
	f2, err := tr.ParseFrame(interHeader(64, 64, 100, false, 0xFF, segReuseMap))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f2, nil)
	for i, want := range ids {
		if got := int(f2.SegmentMap()[i]); got != want {
			t.Fatalf("frame2 reused map[%d] = %d, want %d", i, got, want)
		}
	}
	f2.EndFrame()

	// Frame 3: resolution change -> previous labels must NOT be reused.
	f3, err := tr.ParseFrame(interHeader(128, 64, 100, false, 0xFF, segReuseMap))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f3, nil)
	for i, got := range f3.SegmentMap() {
		if got != 0 {
			t.Fatalf("frame3 map[%d] = %d, want 0 after size change", i, got)
		}
	}
	f3.EndFrame()
}
