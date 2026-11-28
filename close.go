package quicmedia

import "sort"

// CloseStream seals a stream, as if its QUIC FIN had arrived. Every pending
// object is returned sorted by object sequence. Objects with known gaps are
// still returned for diagnostics, but carry Complete=false and Missing ranges.
//
// Later fragments for the stream are rejected with ErrStreamClosed. Calling
// CloseStream more than once is harmless.
func (r *Replayer) CloseStream(streamID uint64) []Object {
	st := r.streams[streamID]
	if st == nil {
		r.streams[streamID] = &streamState{
			objects:   make(map[uint64]*objectState),
			delivered: make(map[uint64]struct{}),
			closed:    true,
		}
		r.stats.StreamsClosed++
		return nil
	}
	if st.closed {
		return nil
	}
	return r.closeStream(streamID, st)
}

// CloseAll seals every open stream and returns all finalized objects, ordered
// by stream ID and then object sequence.
func (r *Replayer) CloseAll() []Object {
	ids := make([]uint64, 0, len(r.streams))
	for id, st := range r.streams {
		if !st.closed {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	var out []Object
	for _, id := range ids {
		out = append(out, r.closeStream(id, r.streams[id])...)
	}
	return out
}

func (r *Replayer) closeStream(streamID uint64, st *streamState) []Object {
	if st.closed {
		return nil
	}
	st.closed = true
	r.stats.StreamsClosed++

	seqs := make([]uint64, 0, len(st.objects))
	for seq := range st.objects {
		seqs = append(seqs, seq)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })

	out := make([]Object, 0, len(seqs))
	for _, seq := range seqs {
		obj := st.objects[seq]
		final := finalizeObject(streamID, obj)
		out = append(out, final)
		st.delivered[seq] = struct{}{}
		delete(st.objects, seq)
		if final.Complete {
			r.stats.CompletedObjects++
		} else {
			r.stats.IncompleteObjects++
		}
	}
	return out
}

func finalizeObject(streamID uint64, obj *objectState) Object {
	start, end, data, missing := joinSegments(obj.segments)
	if len(obj.segments) == 0 && obj.final {
		start, end = obj.finalEnd, obj.finalEnd
		if obj.hasStart && obj.start < end {
			missing = []Range{{Start: obj.start, End: end}}
		}
		return Object{
			StreamID:  streamID,
			ObjectSeq: obj.seq,
			Start:     start,
			End:       end,
			Data:      []byte{},
			Complete:  len(missing) == 0,
			Missing:   missing,
		}
	}
	if obj.hasStart {
		start = obj.start
		if len(obj.segments) > 0 && obj.segments[0].start > start {
			missing = append([]Range{{Start: start, End: obj.segments[0].start}}, missing...)
		}
	}
	if obj.final {
		end = obj.finalEnd
		if lastEnd := lastSegmentEnd(obj.segments); lastEnd < end {
			missing = append(missing, Range{Start: lastEnd, End: end})
		}
	}
	return Object{
		StreamID:  streamID,
		ObjectSeq: obj.seq,
		Start:     start,
		End:       end,
		Data:      data,
		Complete:  len(missing) == 0,
		Missing:   missing,
	}
}

func lastSegmentEnd(segments []segment) uint64 {
	if len(segments) == 0 {
		return 0
	}
	return segments[len(segments)-1].end()
}
