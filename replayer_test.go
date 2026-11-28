package quicmedia

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func push(t *testing.T, r *Replayer, f Fragment) []Object {
	t.Helper()
	out, err := r.Push(f)
	if err != nil {
		t.Fatalf("Push(stream=%d object=%d offset=%d): %v",
			f.StreamID, f.ObjectSeq, f.StreamOffset, err)
	}
	return out
}

func one(t *testing.T, out []Object, stream, object uint64, want string) Object {
	t.Helper()
	if len(out) != 1 {
		t.Fatalf("got %d completed objects, want 1", len(out))
	}
	got := out[0]
	if got.StreamID != stream || got.ObjectSeq != object {
		t.Fatalf("object = (%d,%d), want (%d,%d)",
			got.StreamID, got.ObjectSeq, stream, object)
	}
	if !got.Complete {
		t.Fatalf("object (%d,%d) is incomplete: missing %v",
			stream, object, got.Missing)
	}
	if string(got.Data) != want {
		t.Fatalf("object (%d,%d) data = %q, want %q",
			stream, object, got.Data, want)
	}
	return got
}

func TestObjectsOnSameStreamNeverShareAnOffsetSpace(t *testing.T) {
	r := New()

	first := push(t, r, Fragment{
		StreamID: 7, ObjectSeq: 1, StreamOffset: 0,
		Data: []byte("first"), Final: true,
	})
	one(t, first, 7, 1, "first")

	second := push(t, r, Fragment{
		StreamID: 7, ObjectSeq: 2, StreamOffset: 0,
		Data: []byte("second"), Final: true,
	})
	one(t, second, 7, 2, "second")

	third := push(t, r, Fragment{
		StreamID: 7, ObjectSeq: 3, StreamOffset: 5,
		Data: []byte("third"), First: true, Final: true,
	})
	one(t, third, 7, 3, "third")
}

func TestSameOffsetsOnDifferentStreamsRemainIndependent(t *testing.T) {
	r := New()
	a := push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 9, StreamOffset: 100,
		Data: []byte("alpha"), First: true, Final: true,
	})
	b := push(t, r, Fragment{
		StreamID: 2, ObjectSeq: 9, StreamOffset: 100,
		Data: []byte("beta"), First: true, Final: true,
	})
	one(t, a, 1, 9, "alpha")
	one(t, b, 2, 9, "beta")
}

func TestOutOfOrderFragmentsAndIdenticalOverlap(t *testing.T) {
	r := New()
	base := Fragment{StreamID: 3, ObjectSeq: 11}

	base.StreamOffset, base.Data = 2, []byte("llo")
	if out := push(t, r, base); len(out) != 0 {
		t.Fatalf("object completed too early: %+v", out)
	}

	base.StreamOffset, base.Data = 0, []byte("he")
	if out := push(t, r, base); len(out) != 0 {
		t.Fatalf("object completed too early: %+v", out)
	}

	base.StreamOffset, base.Data = 2, []byte("ll")
	if out := push(t, r, base); len(out) != 0 {
		t.Fatalf("object completed too early: %+v", out)
	}

	base.StreamOffset, base.Data, base.Final = 5, nil, true
	got := one(t, push(t, r, base), 3, 11, "hello")
	if got.Start != 0 || got.End != 5 {
		t.Fatalf("object range = [%d,%d), want [0,5)", got.Start, got.End)
	}
	if r.Stats().OverlapBytes != 2 {
		t.Fatalf("overlap bytes = %d, want 2", r.Stats().OverlapBytes)
	}
}

func TestConflictingOverlapIsRejectedWithoutMutation(t *testing.T) {
	r := New()
	base := Fragment{StreamID: 4, ObjectSeq: 1}

	base.StreamOffset, base.Data, base.First = 10, []byte("abc"), true
	push(t, r, base)

	base.StreamOffset, base.Data, base.First = 11, []byte("XY"), false
	if _, err := r.Push(base); !errors.Is(err, ErrOverlapConflict) {
		t.Fatalf("conflict error = %v, want ErrOverlapConflict", err)
	}

	base.StreamOffset, base.Data, base.First = 10, []byte("abcd"), false
	push(t, r, base)

	base.StreamOffset, base.Data, base.Final = 14, nil, true
	got := one(t, push(t, r, base), 4, 1, "abcd")
	if got.Start != 10 || got.End != 14 {
		t.Fatalf("object range = [%d,%d), want [10,14)", got.Start, got.End)
	}
	if r.Stats().ConflictingBytes != 2 || r.Stats().Rejected != 1 {
		t.Fatalf("stats = %+v, want 2 conflicting bytes and 1 rejection", r.Stats())
	}
}

func TestOverlapPolicies(t *testing.T) {
	t.Run("newest", func(t *testing.T) {
		r := New(WithOverlapPolicy(NewestWins))
		push(t, r, Fragment{
			StreamID: 1, ObjectSeq: 1, StreamOffset: 0, Data: []byte("abcd"),
		})
		push(t, r, Fragment{
			StreamID: 1, ObjectSeq: 1, StreamOffset: 1, Data: []byte("XY"),
		})
		got := one(t, push(t, r, Fragment{
			StreamID: 1, ObjectSeq: 1, StreamOffset: 4, Final: true,
		}), 1, 1, "aXYd")
		if got.Start != 0 || got.End != 4 {
			t.Fatalf("range = [%d,%d), want [0,4)", got.Start, got.End)
		}
	})

	t.Run("oldest", func(t *testing.T) {
		r := New(WithOverlapPolicy(OldestWins))
		push(t, r, Fragment{
			StreamID: 1, ObjectSeq: 1, StreamOffset: 0, Data: []byte("abcd"),
		})
		push(t, r, Fragment{
			StreamID: 1, ObjectSeq: 1, StreamOffset: 1, Data: []byte("XY"),
		})
		one(t, push(t, r, Fragment{
			StreamID: 1, ObjectSeq: 1, StreamOffset: 4, Final: true,
		}), 1, 1, "abcd")
	})
}

func TestCallerCanReuseFragmentBuffer(t *testing.T) {
	r := New()
	buf := []byte("keep")
	push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 0, Data: buf,
	})
	copy(buf, "lost")
	got := one(t, push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 4, Final: true,
	}), 1, 1, "keep")
	if !bytes.Equal(got.Data, []byte("keep")) {
		t.Fatalf("stored data aliases caller buffer: %q", got.Data)
	}
}

func TestCompletedObjectsAreNeverReopened(t *testing.T) {
	r := New()
	one(t, push(t, r, Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 0,
		Data: []byte("done"), Final: true,
	}), 1, 1, "done")

	if _, err := r.Push(Fragment{
		StreamID: 1, ObjectSeq: 1, StreamOffset: 0, Data: []byte("done"),
	}); !errors.Is(err, ErrObjectComplete) {
		t.Fatalf("error = %v, want ErrObjectComplete", err)
	}
}

func TestPendingSequencesAreIndependent(t *testing.T) {
	r := New()
	push(t, r, Fragment{StreamID: 8, ObjectSeq: 9, StreamOffset: 0, Data: []byte("x")})
	push(t, r, Fragment{StreamID: 8, ObjectSeq: 2, StreamOffset: 0, Data: []byte("y")})
	if got, want := r.Pending(8), []uint64{2, 9}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Pending = %v, want %v", got, want)
	}
}
