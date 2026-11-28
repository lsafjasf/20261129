package quicmedia

import (
	"errors"
	"reflect"
	"testing"
)

func TestCloseStreamFinalizesObjectsSeparately(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 100, Data: []byte("abc"),
	})
	push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 2, StreamOffset: 200, Data: []byte("def"),
	})

	out := r.CloseStream(1)
	if len(out) != 2 {
		t.Fatalf("CloseStream returned %d objects, want 2", len(out))
	}
	one(t, out[:1], 1, 1, "abc")
	one(t, out[1:], 1, 2, "def")
	if out[0].Start != 100 || out[1].Start != 200 {
		t.Fatalf("objects lost their independent stream ranges: %+v", out)
	}
}

func TestCloseStreamReportsGapsWithinObject(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 5, ObjectSeq: 7, StreamOffset: 5, Data: []byte("abc"),
	})
	push(t, r, Fragment{
		StreamID: 5, ObjectSeq: 7, StreamOffset: 10, Data: []byte("xyz"),
	})

	out := r.CloseStream(5)
	if len(out) != 1 {
		t.Fatalf("CloseStream returned %d objects, want 1", len(out))
	}
	got := out[0]
	if got.Complete {
		t.Fatal("object with a hole reported as complete")
	}
	if got.Start != 5 || got.End != 13 {
		t.Fatalf("range = [%d,%d), want [5,13)", got.Start, got.End)
	}
	if want := []Range{{Start: 8, End: 10}}; !reflect.DeepEqual(got.Missing, want) {
		t.Fatalf("Missing = %v, want %v", got.Missing, want)
	}
	if string(got.Data) != "abcxyz" {
		t.Fatalf("diagnostic data = %q, want %q", got.Data, "abcxyz")
	}
}

func TestCloseStreamRejectsLateFragments(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 2, ObjectSeq: 1, StreamOffset: 0, Data: []byte("abc"),
	})
	r.CloseStream(2)

	if _, err := r.Push(Fragment{
		StreamID: 2, ObjectSeq: 1, StreamOffset: 3, Data: []byte("d"),
	}); !errors.Is(err, ErrStreamClosed) {
		t.Fatalf("error = %v, want ErrStreamClosed", err)
	}
	if !r.StreamClosed(2) {
		t.Fatal("StreamClosed = false after CloseStream")
	}
}

func TestPureStreamFinDoesNotInventAnObject(t *testing.T) {
	r := New()
	out := push(t, r, Fragment{StreamID: 9, StreamFin: true})
	if len(out) != 0 {
		t.Fatalf("pure FIN returned objects: %+v", out)
	}
	if !r.StreamClosed(9) {
		t.Fatal("stream was not closed by FIN")
	}
}

func TestStreamFinReturnsAllPendingObjects(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 3, ObjectSeq: 4, StreamOffset: 0, Data: []byte("first"),
	})
	out := push(t, r, Fragment{
		StreamID: 3, ObjectSeq: 2, StreamOffset: 50,
		Data: []byte("second"), StreamFin: true,
	})
	if len(out) != 2 {
		t.Fatalf("FIN returned %d objects, want 2", len(out))
	}
	one(t, out[:1], 3, 2, "second")
	one(t, out[1:], 3, 4, "first")
	if _, err := r.Push(Fragment{
		StreamID: 3, ObjectSeq: 5, StreamOffset: 0, Data: []byte("late"),
	}); !errors.Is(err, ErrStreamClosed) {
		t.Fatalf("post-FIN error = %v, want ErrStreamClosed", err)
	}
}

func TestObjectsCompleteOutOfSequenceOrder(t *testing.T) {
	r := New()

	high := push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 10, StreamOffset: 0,
		Data: []byte("high"), Final: true,
	})
	one(t, high, 1, 10, "high")

	if got := r.Pending(1); !reflect.DeepEqual(got, []uint64{}) && len(got) != 0 {
		t.Fatalf("Pending after high completion = %v, want none", got)
	}

	push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 2, StreamOffset: 0, Data: []byte("lo"),
	})
	low := push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 2, StreamOffset: 2,
		Data: []byte("w"), Final: true,
	})
	one(t, low, 1, 2, "low")
}

func TestCloseAllOrdersStreamsAndObjects(t *testing.T) {
	r := New()
	push(t, r, Fragment{StreamID: 2, ObjectSeq: 1, StreamOffset: 0, Data: []byte("b")})
	push(t, r, Fragment{StreamID: 1, ObjectSeq: 9, StreamOffset: 0, Data: []byte("z")})
	push(t, r, Fragment{StreamID: 1, ObjectSeq: 3, StreamOffset: 0, Data: []byte("a")})

	out := r.CloseAll()
	if len(out) != 3 {
		t.Fatalf("CloseAll returned %d objects, want 3", len(out))
	}
	want := [][2]uint64{{1, 3}, {1, 9}, {2, 1}}
	for i, key := range want {
		if out[i].StreamID != key[0] || out[i].ObjectSeq != key[1] {
			t.Fatalf("object %d = (%d,%d), want (%d,%d)", i,
				out[i].StreamID, out[i].ObjectSeq, key[0], key[1])
		}
	}
}

func TestFinalBoundsAreEnforced(t *testing.T) {
	r := New()
	push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 10,
		Data: []byte("abc"), First: true,
	})
	if out := push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 15, Final: true,
	}); len(out) != 0 {
		t.Fatalf("object with a gap completed too early: %+v", out)
	}
	if _, err := r.Push(Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 16, Data: []byte("z"),
	}); !errors.Is(err, ErrDataAfterFinal) {
		t.Fatalf("after-final error = %v, want ErrDataAfterFinal", err)
	}
	if _, err := r.Push(Fragment{
		StreamID: 1, ObjectSeq: 2, StreamOffset: 10,
		Data: []byte("abc"), First: true, Final: true,
	}); err != nil {
		t.Fatalf("other object affected by final bound: %v", err)
	}
}
