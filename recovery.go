package livewindow

// ResumePlan tells a recovering client exactly what it may request.
type ResumePlan struct {
	// Seq is the first media sequence the client may safely request.
	// It is guaranteed to be resolvable when Resumable is true.
	Seq uint64
	// Resumable is false when the window is empty or nothing at or after
	// the requested position is available; the client must wait for the
	// live edge instead of requesting history.
	Resumable bool
	// Clamped is true when the requested position was outside the window
	// (aged out or past the live edge) and had to be moved.
	Clamped bool
	// Requested is the position the client asked for.
	Requested uint64
	// DroppedRefs lists reference IDs (subtitles, chapters) that point at
	// aged-out or missing sequences and must be discarded locally so the
	// client never fetches nonexistent historical objects.
	DroppedRefs []string
	// KeptRefs lists reference IDs that remain fully resolvable.
	KeptRefs []string
}

// PlanResume computes a safe recovery position for a client that last saw
// requestedSeq, and filters its held references so no request can target an
// evicted or missing object.
func (w *Window) PlanResume(requestedSeq uint64, heldRefs []Reference) ResumePlan {
	plan := ResumePlan{Requested: requestedSeq}

	first, next, ok := w.Bounds()
	if !ok {
		plan.DroppedRefs = dropAll(heldRefs)
		return plan
	}

	switch {
	case requestedSeq < first:
		plan.Clamped = true
	case requestedSeq >= next:
		plan.Clamped = true
		requestedSeq = next - 1
	}

	seq, err := w.NextResolvable(requestedSeq)
	if err != nil {
		plan.DroppedRefs = dropAll(heldRefs)
		return plan
	}
	if seq != requestedSeq {
		plan.Clamped = true
	}
	plan.Seq = seq
	plan.Resumable = true

	for _, ref := range heldRefs {
		if w.CheckReference(ref).Usable() {
			plan.KeptRefs = append(plan.KeptRefs, ref.ID)
		} else {
			plan.DroppedRefs = append(plan.DroppedRefs, ref.ID)
		}
	}
	return plan
}

func dropAll(refs []Reference) []string {
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.ID)
	}
	return ids
}
