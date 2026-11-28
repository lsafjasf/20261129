package redundancy

import "time"

// sweeper periodically releases positions whose timeout window has elapsed,
// even when no new traffic arrives to trigger overflow.
func (b *Buffer) sweeper() {
	ticker := time.NewTicker(b.cfg.SweepInterval)
	defer func() {
		ticker.Stop()
		close(b.doneCh)
	}()
	for {
		select {
		case <-ticker.C:
			b.sweep()
		case <-b.stopCh:
			return
		}
	}
}

// sweep releases all buffered positions whose deadline has passed.
func (b *Buffer) sweep() {
	now := b.cfg.Now()

	b.mu.Lock()
	var pending []Outcome
	for ssrc, s := range b.streams {
		drop := 0
		for drop < s.n && !s.ring[drop].deadline.After(now) {
			drop++
		}
		if drop == 0 {
			continue
		}
		pending = append(pending, b.flushLocked(s, drop, now)...)
		b.stats.TimeoutFlushes += uint64(drop)
		if s.n == 0 {
			delete(b.streams, ssrc)
		}
	}
	b.pruneSSRCOrder()
	b.mu.Unlock()

	for _, o := range pending {
		b.deliver(o)
	}
}

// Flush immediately releases every buffered position across all SSRCs.
// Already-pending packets are emitted in SSRC first-appearance order, then
// sequence order; the buffer is empty afterwards.
func (b *Buffer) Flush() {
	now := b.cfg.Now()

	b.mu.Lock()
	var pending []Outcome
	for _, ssrc := range b.ssrcOrder {
		s, ok := b.streams[ssrc]
		if !ok {
			continue
		}
		pending = append(pending, b.flushLocked(s, s.n, now)...)
		delete(b.streams, ssrc)
	}
	b.ssrcOrder = b.ssrcOrder[:0]
	b.mu.Unlock()

	for _, o := range pending {
		b.deliver(o)
	}
}

// pruneSSRCOrder drops evicted SSRC markers from the ordering slice.
func (b *Buffer) pruneSSRCOrder() {
	kept := b.ssrcOrder[:0]
	for _, ssrc := range b.ssrcOrder {
		if _, ok := b.streams[ssrc]; ok {
			kept = append(kept, ssrc)
		}
	}
	b.ssrcOrder = kept
}

// Stats returns a snapshot of the monotonic counters.
func (b *Buffer) Stats() Stats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

// Close stops the background sweeper. Buffered outcomes are not flushed; call
// Flush first if they must be delivered. Close is idempotent and the output
// channel is left open so callers own its lifecycle.
func (b *Buffer) Close() {
	b.stopOnce.Do(func() {
		close(b.stopCh)
	})
	<-b.doneCh
}
