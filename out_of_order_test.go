package quicmedia

import (
	"errors"
	"testing"
)

func TestFinalFragmentFirstWaitsForObjectStart(t *testing.T) {
	r := New()
	base := Fragment{StreamID: 6, ObjectSeq: 12}

	base.StreamOffset, base.Data, base.Final = 100, []byte("tail"), true
	if out := push(t, r, base); len(out) != 0 {
		t.Fatalf("final-only fragment was treated as the whole object: %+v", out)
	}

	base.StreamOffset, base.Data, base.Final = 96, []byte("head"), false
	base.First = true
	got := one(t, push(t, r, base), 6, 12, "headtail")
	if got.Start != 96 || got.End != 104 {
		t.Fatalf("range = [%d,%d), want [96,104)", got.Start, got.End)
	}
}

func TestUnknownStartIsResolvedAtStreamClose(t *testing.T) {
	r := New()
	if out := push(t, r, Fragment{
		StreamID: 6, ObjectSeq: 13, StreamOffset: 200,
		Data: []byte("object"), Final: true,
	}); len(out) != 0 {
		t.Fatalf("object without a known start completed early: %+v", out)
	}

	out := r.CloseStream(6)
	if len(out) != 1 {
		t.Fatalf("CloseStream returned %d objects, want 1", len(out))
	}
	got := one(t, out, 6, 13, "object")
	if got.Start != 200 || got.End != 206 {
		t.Fatalf("range = [%d,%d), want [200,206)", got.Start, got.End)
	}
}

func TestDeclaredStartReportsMissingPrefixAtClose(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 6, ObjectSeq: 14, StreamOffset: 50,
		Data: []byte("prefix"), First: true,
	})
	push(t, r, Fragment{
		StreamID: 6, ObjectSeq: 14, StreamOffset: 60,
		Data: []byte("suffix"),
	})

	out := r.CloseStream(6)
	if len(out) != 1 {
		t.Fatalf("CloseStream returned %d objects, want 1", len(out))
	}
	if out[0].Complete {
		t.Fatal("missing prefix reported as complete")
	}
	if len(out[0].Missing) != 1 ||
		out[0].Missing[0] != (Range{Start: 56, End: 60}) {
		t.Fatalf("Missing = %v, want [{56 60}]", out[0].Missing)
	}
}

func TestZeroOffsetCannotResetDeclaredStart(t *testing.T) {
	r := New()
	base := Fragment{
		StreamID: 6, ObjectSeq: 15, StreamOffset: 10,
		Data: []byte("abc"), First: true,
	}
	push(t, r, base)

	if _, err := r.Push(Fragment{
		StreamID: 6, ObjectSeq: 15, StreamOffset: 0, Data: []byte("x"),
	}); !errors.Is(err, ErrDataBeforeStart) {
		t.Fatalf("error = %v, want ErrDataBeforeStart", err)
	}

	base.StreamOffset, base.Data, base.First, base.Final = 13, nil, false, true
	one(t, push(t, r, base), 6, 15, "abc")
}

func TestEmptyObjectAtKnownStartCompletesAtClose(t *testing.T) {
	r := New()
	if out := push(t, r, Fragment{
		StreamID: 6, ObjectSeq: 16, StreamOffset: 10, First: true, Final: true,
	}); len(out) != 0 {
		t.Fatalf("empty object completed before stream close: %+v", out)
	}

	out := r.CloseStream(6)
	if len(out) != 1 {
		t.Fatalf("CloseStream returned %d objects, want 1", len(out))
	}
	if !out[0].Complete || out[0].Start != 10 || out[0].End != 10 ||
		len(out[0].Data) != 0 {
		t.Fatalf("empty object = %+v, want complete [10,10)", out[0])
	}
}

func TestRejectedFirstFragmentDoesNotMutateStart(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 6, ObjectSeq: 17, StreamOffset: 100, Data: []byte("tail"),
	})
	if _, err := r.Push(Fragment{
		StreamID: 6, ObjectSeq: 17, StreamOffset: 96,
		Data: []byte("head"), First: true, Final: true,
	}); !errors.Is(err, ErrDataAfterFinal) {
		t.Fatalf("error = %v, want ErrDataAfterFinal", err)
	}

	out := r.CloseStream(6)
	if len(out) != 1 {
		t.Fatalf("CloseStream returned %d objects, want 1", len(out))
	}
	if out[0].Start != 100 || !out[0].Complete {
		t.Fatalf("rejected First changed object state: %+v", out[0])
	}
}
