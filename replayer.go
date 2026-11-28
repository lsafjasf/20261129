package quicmedia

import (
	"fmt"
	"sort"
)

type objectState struct {
	seq      uint64
	segments []segment
	start    uint64
	hasStart bool
	final    bool
	finalEnd uint64
}

type streamState struct {
	objects   map[uint64]*objectState
	delivered map[uint64]struct{}
	closed    bool
}

// Replayer reconstructs objects across any number of QUIC streams.
//
// Each (StreamID, ObjectSeq) pair is an independent byte space. Fragments may
// arrive in any order across objects and streams, and objects may complete out
// of sequence order. A completed object is returned by Push immediately; it
// never waits for lower-numbered objects.
//
// Replayer is not safe for concurrent use.
type Replayer struct {
	streams map[uint64]*streamState
	overlap OverlapPolicy
	stats   Stats
}

// New creates a Replayer.
func New(opts ...Option) *Replayer {
	r := &Replayer{streams: make(map[uint64]*streamState)}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// Stats returns a snapshot of the cumulative counters.
func (r *Replayer) Stats() Stats { return r.stats }

// StreamClosed reports whether FIN was observed or CloseStream was called.
func (r *Replayer) StreamClosed(streamID uint64) bool {
	st := r.streams[streamID]
	return st != nil && st.closed
}

// Push consumes one fragment and returns objects completed by it.
//
// A return value of (nil, nil) is normal: the object may still be waiting for
// another offset range. Stream FIN seals all remaining objects on that stream;
// those objects are returned too, with Complete set to false if gaps remain.
func (r *Replayer) Push(f Fragment) ([]Object, error) {
	if len(f.Data) == 0 && !f.Final && !f.StreamFin {
		r.stats.Rejected++
		return nil, fmt.Errorf("%w: empty fragment is neither final nor stream FIN", ErrInvalidFragment)
	}
	dataLen := uint64(len(f.Data))
	if dataLen > ^uint64(0)-f.StreamOffset {
		r.stats.Rejected++
		return nil, fmt.Errorf("%w: stream range overflows uint64", ErrInvalidFragment)
	}

	st := r.streams[f.StreamID]
	if st == nil {
		st = &streamState{
			objects:   make(map[uint64]*objectState),
			delivered: make(map[uint64]struct{}),
		}
		r.streams[f.StreamID] = st
	}
	if st.closed {
		r.stats.Rejected++
		return nil, fmt.Errorf("%w: stream %d", ErrStreamClosed, f.StreamID)
	}
	if len(f.Data) == 0 && !f.Final && f.StreamFin {
		return r.closeStream(f.StreamID, st), nil
	}
	if _, ok := st.delivered[f.ObjectSeq]; ok {
		r.stats.Rejected++
		return nil, fmt.Errorf("%w: stream %d object %d",
			ErrObjectComplete, f.StreamID, f.ObjectSeq)
	}

	obj := st.objects[f.ObjectSeq]
	isNew := obj == nil
	if obj == nil {
		obj = &objectState{seq: f.ObjectSeq}
	}

	end := f.StreamOffset + dataLen
	nextStart, nextHasStart := obj.start, obj.hasStart
	if f.First {
		if obj.hasStart && obj.start != f.StreamOffset {
			r.stats.Rejected++
			return nil, fmt.Errorf("%w: stream %d object %d: %d != %d",
				ErrStartConflict, f.StreamID, f.ObjectSeq, f.StreamOffset, obj.start)
		}
		if len(obj.segments) > 0 && obj.segments[0].start < f.StreamOffset {
			r.stats.Rejected++
			return nil, fmt.Errorf("%w: buffered data begins at %d, start is %d",
				ErrDataBeforeStart, obj.segments[0].start, f.StreamOffset)
		}
		nextStart, nextHasStart = f.StreamOffset, true
	} else if f.StreamOffset == 0 && !obj.hasStart {
		nextStart, nextHasStart = 0, true
	}
	if nextHasStart && f.StreamOffset < nextStart {
		r.stats.Rejected++
		return nil, fmt.Errorf("%w: range starts at %d, start is %d",
			ErrDataBeforeStart, f.StreamOffset, nextStart)
	}
	if obj.final {
		if end > obj.finalEnd {
			r.stats.Rejected++
			return nil, fmt.Errorf("%w: range ends at %d, final is %d",
				ErrDataAfterFinal, end, obj.finalEnd)
		}
		if f.Final && end != obj.finalEnd {
			r.stats.Rejected++
			return nil, fmt.Errorf("%w: stream %d object %d: %d != %d",
				ErrFinalConflict, f.StreamID, f.ObjectSeq, end, obj.finalEnd)
		}
	}
	if f.Final && len(obj.segments) > 0 {
		if obj.segments[len(obj.segments)-1].end() > end {
			r.stats.Rejected++
			return nil, fmt.Errorf("%w: existing data ends after %d",
				ErrDataAfterFinal, end)
		}
	}

	data := append([]byte(nil), f.Data...)
	merged, overlapBytes, conflictBytes, err := addSegment(
		obj.segments, f.StreamOffset, data, r.overlap,
	)
	r.stats.OverlapBytes += overlapBytes
	r.stats.ConflictingBytes += conflictBytes
	if err != nil {
		r.stats.Rejected++
		return nil, fmt.Errorf("stream %d object %d: %w",
			f.StreamID, f.ObjectSeq, err)
	}
	obj.segments = merged
	obj.start, obj.hasStart = nextStart, nextHasStart
	if f.Final {
		obj.final = true
		obj.finalEnd = end
	}
	if isNew {
		st.objects[f.ObjectSeq] = obj
	}
	r.stats.Fragments++
	r.stats.Bytes += dataLen

	if f.StreamFin {
		return r.closeStream(f.StreamID, st), nil
	}
	if obj.final {
		if out, ok := r.collect(f.StreamID, st, obj); ok {
			return []Object{out}, nil
		}
	}
	return nil, nil
}

func (r *Replayer) collect(streamID uint64, st *streamState, obj *objectState) (Object, bool) {
	if len(obj.segments) == 0 {
		return Object{}, false
	}
	if !obj.hasStart || obj.segments[0].start != obj.start {
		return Object{}, false
	}
	if obj.segments[len(obj.segments)-1].end() != obj.finalEnd {
		return Object{}, false
	}
	start, end, data, missing := joinSegments(obj.segments)
	if len(missing) > 0 {
		return Object{}, false
	}
	out := Object{
		StreamID:  streamID,
		ObjectSeq: obj.seq,
		Start:     start,
		End:       end,
		Data:      data,
		Complete:  true,
	}
	st.delivered[obj.seq] = struct{}{}
	delete(st.objects, obj.seq)
	r.stats.CompletedObjects++
	return out, true
}

// Pending returns object sequences currently buffered for a stream, sorted.
// It is intended for diagnostics and does not seal or remove anything.
func (r *Replayer) Pending(streamID uint64) []uint64 {
	st := r.streams[streamID]
	if st == nil {
		return nil
	}
	seqs := make([]uint64, 0, len(st.objects))
	for seq := range st.objects {
		seqs = append(seqs, seq)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	return seqs
}
