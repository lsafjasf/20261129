package livewindow

import "testing"

func publishedWindow(first, count uint64) *Window {
	w := NewWindow()
	for i := uint64(0); i < count; i++ {
		w.Publish(first + i)
	}
	return w
}

func TestStatusOfAgedOutVsMissing(t *testing.T) {
	w := publishedWindow(0, 20) // [0, 20)
	w.EvictBelow(10)            // window now [10, 20)
	w.MarkMissing(15)           // gap inside the window

	cases := []struct {
		seq  uint64
		want Status
	}{
		{3, StatusAgedOut},
		{10, StatusResolvable},
		{15, StatusMissing},
		{19, StatusResolvable},
		{20, StatusNotYetAvailable},
	}
	for _, c := range cases {
		if got := w.StatusOf(c.seq); got != c.want {
			t.Errorf("StatusOf(%d) = %v, want %v", c.seq, got, c.want)
		}
	}
}

func TestEvictBelowClearsMissingMarks(t *testing.T) {
	w := publishedWindow(0, 10)
	w.MarkMissing(4)
	w.EvictBelow(6)
	if got := w.StatusOf(4); got != StatusAgedOut {
		t.Errorf("StatusOf(4) = %v, want %v", got, StatusAgedOut)
	}
}

func TestCheckReferenceStaleVsBroken(t *testing.T) {
	w := publishedWindow(0, 20)
	w.EvictBelow(10)
	w.MarkMissing(15)

	stale := w.CheckReference(Reference{Kind: RefSubtitle, ID: "sub-1", Seqs: []uint64{5, 6}})
	if stale.Status != RefStale || stale.Usable() {
		t.Errorf("stale subtitle: got %v usable=%v", stale.Status, stale.Usable())
	}

	broken := w.CheckReference(Reference{Kind: RefChapter, ID: "ch-1", Seqs: []uint64{12, 15}})
	if broken.Status != RefBroken {
		t.Errorf("broken chapter: got %v, want %v", broken.Status, RefBroken)
	}

	// A gap must not be masked by aging in the same reference.
	mixed := w.CheckReference(Reference{Kind: RefChapter, ID: "ch-2", Seqs: []uint64{5, 15}})
	if mixed.Status != RefBroken {
		t.Errorf("mixed ref: got %v, want %v", mixed.Status, RefBroken)
	}

	ok := w.CheckReference(Reference{Kind: RefSubtitle, ID: "sub-2", Seqs: []uint64{16, 17}})
	if ok.Status != RefOK || !ok.Usable() {
		t.Errorf("ok subtitle: got %v usable=%v", ok.Status, ok.Usable())
	}

	pending := w.CheckReference(Reference{Kind: RefChapter, ID: "ch-3", Seqs: []uint64{25}})
	if pending.Status != RefPending {
		t.Errorf("pending chapter: got %v, want %v", pending.Status, RefPending)
	}
}

func TestPlanResumeClampsAgedOut(t *testing.T) {
	w := publishedWindow(0, 20)
	w.EvictBelow(10)

	refs := []Reference{
		{Kind: RefSubtitle, ID: "old-sub", Seqs: []uint64{4}},
		{Kind: RefSubtitle, ID: "live-sub", Seqs: []uint64{12}},
		{Kind: RefChapter, ID: "old-ch", Seqs: []uint64{2, 3}},
	}
	plan := w.PlanResume(4, refs)

	if !plan.Resumable || !plan.Clamped {
		t.Fatalf("plan = %+v, want resumable and clamped", plan)
	}
	if plan.Seq != 10 {
		t.Errorf("plan.Seq = %d, want 10 (window edge)", plan.Seq)
	}
	if w.StatusOf(plan.Seq) != StatusResolvable {
		t.Errorf("plan.Seq %d is not resolvable", plan.Seq)
	}
	wantDropped := map[string]bool{"old-sub": true, "old-ch": true}
	if len(plan.DroppedRefs) != 2 {
		t.Fatalf("DroppedRefs = %v, want 2 entries", plan.DroppedRefs)
	}
	for _, id := range plan.DroppedRefs {
		if !wantDropped[id] {
			t.Errorf("unexpected dropped ref %q", id)
		}
	}
	if len(plan.KeptRefs) != 1 || plan.KeptRefs[0] != "live-sub" {
		t.Errorf("KeptRefs = %v, want [live-sub]", plan.KeptRefs)
	}
}

func TestPlanResumeSkipsMissingGap(t *testing.T) {
	w := publishedWindow(0, 10)
	w.MarkMissing(5)
	w.MarkMissing(6)

	plan := w.PlanResume(5, nil)
	if !plan.Resumable || plan.Seq != 7 {
		t.Errorf("plan = %+v, want resumable at seq 7", plan)
	}
}

func TestPlanResumeNeverRequestsNonexistent(t *testing.T) {
	// Empty window: nothing may be requested.
	plan := NewWindow().PlanResume(42, []Reference{{Kind: RefSubtitle, ID: "s", Seqs: []uint64{42}}})
	if plan.Resumable {
		t.Errorf("empty window must not be resumable: %+v", plan)
	}
	if len(plan.DroppedRefs) != 1 {
		t.Errorf("empty window must drop all refs: %v", plan.DroppedRefs)
	}

	// Past the live edge: clamp back to the newest available segment.
	w := publishedWindow(0, 5)
	plan = w.PlanResume(99, nil)
	if !plan.Resumable || plan.Seq != 4 || !plan.Clamped {
		t.Errorf("past-edge plan = %+v, want resumable clamped at 4", plan)
	}

	// Everything at/after the request is missing: refuse rather than
	// hand out a nonexistent sequence.
	w.MarkMissing(3)
	w.MarkMissing(4)
	plan = w.PlanResume(3, nil)
	if plan.Resumable {
		t.Errorf("all-missing tail must not be resumable: %+v", plan)
	}
}

func TestNextResolvable(t *testing.T) {
	w := publishedWindow(0, 10)
	w.MarkMissing(2)
	w.EvictBelow(1)

	if seq, err := w.NextResolvable(0); err != nil || seq != 1 {
		t.Errorf("NextResolvable(0) = %d, %v; want 1, nil", seq, err)
	}
	if seq, err := w.NextResolvable(2); err != nil || seq != 3 {
		t.Errorf("NextResolvable(2) = %d, %v; want 3, nil", seq, err)
	}
	if _, err := NewWindow().NextResolvable(0); err == nil {
		t.Error("NextResolvable on empty window should fail")
	}
}
