package vp9seg

import "testing"

// segTemporalUpdate writes params with update_map=1, temporal_update=1,
// uniform tree probs and the given pred probs.
func segTemporalUpdate(pred0, pred1, pred2 int) func(w *bitWriter) {
	return func(w *bitWriter) {
		w.Bit(1) // enabled
		w.Bit(1) // update_map
		for i := 0; i < 7; i++ {
			w.Bit(1)
			w.Bits(128, 8)
		}
		w.Bit(1) // temporal_update
		for _, p := range []int{pred0, pred1, pred2} {
			w.Bit(1)
			w.Bits(uint32(p), 8)
		}
		w.Bit(0) // update_data = 0
	}
}

// encodeTemporalMap encodes a temporal-update segment map: for each block a
// predicted flag (prob 255), and when unpredicted a 3-bit tree-coded id
// (prob 128).
func encodeTemporalMap(flags []int, ids []int) []byte {
	enc := newBoolEncoder()
	enc.Bool(0, 128) // marker
	for i, fl := range flags {
		enc.Bool(fl, 255)
		if fl == 0 {
			for b := 2; b >= 0; b-- {
				enc.Bool((ids[i]>>b)&1, 128)
			}
		}
	}
	return enc.Bytes()
}

func setupMapFrame(t *testing.T, tr *Tracker, ids []int) {
	t.Helper()
	f, err := tr.ParseFrame(keyframeHeader(64, 64, 100, segKeepFeaturesUpdateMap))
	if err != nil {
		t.Fatal(err)
	}
	bd, err := NewBoolDecoder(encodeSegmentIDs(ids))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f, bd)
	f.EndFrame()
}

func TestTemporalPredictionReusesPrevMap(t *testing.T) {
	tr := NewTracker()
	n := 64
	ids := make([]int, n)
	for i := range ids {
		ids[i] = (i * 3) % 8
	}
	setupMapFrame(t, tr, ids)

	// Inter frame: temporal update, every block predicted -> copy prev map.
	f2, err := tr.ParseFrame(interHeader(64, 64, 100, false, 0xFF, segTemporalUpdate(255, 255, 255)))
	if err != nil {
		t.Fatal(err)
	}
	flags := make([]int, n) // all zero -> wait, 1 means predicted
	for i := range flags {
		flags[i] = 1
	}
	bd, err := NewBoolDecoder(encodeTemporalMap(flags, nil))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f2, bd)
	for i, want := range ids {
		if got := int(f2.SegmentMap()[i]); got != want {
			t.Fatalf("predicted map[%d] = %d, want %d", i, got, want)
		}
	}
	f2.EndFrame()
}

func TestTemporalPredictionMixed(t *testing.T) {
	tr := NewTracker()
	n := 64
	prev := make([]int, n)
	for i := range prev {
		prev[i] = 1
	}
	setupMapFrame(t, tr, prev)

	f2, err := tr.ParseFrame(interHeader(64, 64, 100, false, 0xFF, segTemporalUpdate(255, 255, 255)))
	if err != nil {
		t.Fatal(err)
	}
	flags := make([]int, n)
	newIDs := make([]int, n)
	for i := range flags {
		if i%2 == 0 {
			flags[i] = 1 // predicted -> prev (1)
		} else {
			flags[i] = 0
			newIDs[i] = 5 // explicitly coded
		}
	}
	bd, err := NewBoolDecoder(encodeTemporalMap(flags, newIDs))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f2, bd)
	for i := 0; i < n; i++ {
		want := 1
		if i%2 != 0 {
			want = 5
		}
		if got := int(f2.SegmentMap()[i]); got != want {
			t.Fatalf("map[%d] = %d, want %d", i, got, want)
		}
	}
	f2.EndFrame()
}

func TestErrorResilientInvalidatesPrevMap(t *testing.T) {
	tr := NewTracker()
	n := 64
	ids := make([]int, n)
	for i := range ids {
		ids[i] = 3
	}
	setupMapFrame(t, tr, ids)

	// Error-resilient inter frame must not reuse the previous labels.
	f2, err := tr.ParseFrame(interHeader(64, 64, 100, true, 0xFF, segReuseMap))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f2, nil)
	for i, got := range f2.SegmentMap() {
		if got != 0 {
			t.Fatalf("map[%d] = %d, want 0 for error-resilient frame", i, got)
		}
	}
	f2.EndFrame()
}

// intraOnlyHeader builds a show_frame=0 intra-only frame header.
func intraOnlyHeader(width, height, baseQ int, writeSeg func(w *bitWriter)) []byte {
	w := &bitWriter{}
	w.Bits(2, 2)
	w.Bit(0) // profile
	w.Bit(0)
	w.Bit(0)     // show_existing_frame
	w.Bit(1)     // frame_type = inter
	w.Bit(0)     // show_frame = 0
	w.Bit(0)     // error_resilient
	w.Bit(1)     // intra_only
	w.Bits(0, 2) // reset_frame_context
	w.Bits(0x498342, 24)
	w.Bits(0xFF, 8) // refresh_frame_flags
	w.Bits(uint32(width-1), 16)
	w.Bits(uint32(height-1), 16)
	w.Bit(0) // render size same
	w.Bit(1) // refresh_frame_context
	w.Bit(1) // frame_parallel
	w.Bits(0, 2)
	w.Bits(0, 6)
	w.Bits(0, 3)
	w.Bit(0)
	w.Bits(uint32(baseQ), 8)
	w.Bit(0)
	w.Bit(0)
	w.Bit(0)
	if writeSeg != nil {
		writeSeg(w)
	} else {
		w.Bit(0)
	}
	w.Bit(0)
	w.Bits(0, 16)
	return w.Bytes()
}

func TestIntraOnlyInvalidatesPrevMap(t *testing.T) {
	tr := NewTracker()
	n := 64
	ids := make([]int, n)
	for i := range ids {
		ids[i] = 2
	}
	setupMapFrame(t, tr, ids)

	f2, err := tr.ParseFrame(intraOnlyHeader(64, 64, 100, segReuseMap))
	if err != nil {
		t.Fatal(err)
	}
	if !f2.Header.IntraOnly {
		t.Fatal("expected intra-only frame")
	}
	decodeAll(f2, nil)
	for i, got := range f2.SegmentMap() {
		if got != 0 {
			t.Fatalf("map[%d] = %d, want 0 for intra-only frame", i, got)
		}
	}
	f2.EndFrame()
}

func TestQPMapEndToEnd(t *testing.T) {
	tr := NewTracker()
	n := 64
	ids := make([]int, n)
	for i := range ids {
		ids[i] = i % 3 // segments 0,1,2
	}
	// Keyframe carrying both feature data and a map update.
	combined := func(w *bitWriter) {
		w.Bit(1) // enabled
		w.Bit(1) // update_map
		for i := 0; i < 7; i++ {
			w.Bit(1)
			w.Bits(128, 8)
		}
		w.Bit(0) // temporal_update
		w.Bit(1) // update_data
		w.Bit(0) // delta mode
		for seg := 0; seg < 8; seg++ {
			switch seg {
			case 1:
				w.Bit(1)
				w.Bits(10, 8)
				w.Bit(1) // -10
			case 2:
				w.Bit(1)
				w.Bits(20, 8)
				w.Bit(0) // +20
			default:
				w.Bit(0)
			}
			w.Bit(0)
			w.Bit(0)
			w.Bit(0)
		}
	}
	f, err := tr.ParseFrame(keyframeHeader(64, 64, 100, combined))
	if err != nil {
		t.Fatal(err)
	}
	bd, err := NewBoolDecoder(encodeSegmentIDs(ids))
	if err != nil {
		t.Fatal(err)
	}
	decodeAll(f, bd)
	f.EndFrame()

	qp := f.QPMap()
	wantQ := []int{100, 90, 120}
	for i, id := range ids {
		if qp[i] != wantQ[id] {
			t.Fatalf("qp[%d] = %d, want %d (segment %d)", i, qp[i], wantQ[id], id)
		}
	}
	if got := f.QPAt(0, 1); got != 90 {
		t.Fatalf("QPAt(0,1) = %d, want 90", got)
	}
}

func TestLossless(t *testing.T) {
	seg := NewSegmentation()
	seg.Enabled = true
	seg.FeatureEnabled[2][SegLvlAltQ] = true
	seg.FeatureData[2][SegLvlAltQ] = 5
	if !seg.Lossless(0, 0, 0, 0, 0) {
		t.Fatal("segment 0 with q=0 should be lossless")
	}
	if seg.Lossless(2, 0, 0, 0, 0) {
		t.Fatal("segment 2 with q=5 should not be lossless")
	}
	if seg.Lossless(0, 0, 1, 0, 0) {
		t.Fatal("nonzero delta-q should not be lossless")
	}
}

func TestFrameSizeWithRefs(t *testing.T) {
	tr := NewTracker()
	f1, err := tr.ParseFrame(keyframeHeader(128, 96, 100, nil))
	if err != nil {
		t.Fatal(err)
	}
	f1.EndFrame()
	for i, ref := range tr.Refs {
		if !ref.Valid || ref.Width != 128 || ref.Height != 96 {
			t.Fatalf("ref slot %d = %+v, want 128x96 valid", i, ref)
		}
	}
	// Inter frame taking its size from ref slot 0 (found_ref on first ref).
	w := &bitWriter{}
	w.Bits(2, 2)
	w.Bit(0)
	w.Bit(0)
	w.Bit(0)
	w.Bit(1) // inter
	w.Bit(1) // show_frame
	w.Bit(0) // error_resilient
	w.Bits(0, 2)
	w.Bits(0, 8) // refresh nothing
	for i := 0; i < 3; i++ {
		w.Bits(0, 3)
		w.Bit(0)
	}
	w.Bit(1) // found_ref for ref 0 -> 128x96
	w.Bit(0) // render size same
	w.Bit(0) // allow_high_precision_mv
	w.Bit(1) // switchable interp filter
	w.Bit(1)
	w.Bit(1)
	w.Bits(0, 2)
	w.Bits(0, 6)
	w.Bits(0, 3)
	w.Bit(0)
	w.Bits(100, 8)
	w.Bit(0)
	w.Bit(0)
	w.Bit(0)
	w.Bit(0) // segmentation disabled
	w.Bit(0) // tile rows
	w.Bits(0, 16)
	f2, err := tr.ParseFrame(w.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if f2.Header.Width != 128 || f2.Header.Height != 96 {
		t.Fatalf("size from ref = %dx%d, want 128x96", f2.Header.Width, f2.Header.Height)
	}
	f2.EndFrame()
}
