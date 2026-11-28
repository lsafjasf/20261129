package drm

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentAccess(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	now := base
	armEpoch(t, s, 1, kid(1), now)

	const goroutines = 16
	var wg sync.WaitGroup
	var seq atomic.Uint64
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = s.PhaseAt(1, now)
				_ = s.State()
				_ = s.Snapshot(now)
				_ = s.SubmitSample(Sample{
					Sequence: seq.Add(1),
					Epoch:    1,
					KeyID:    kid(1),
				}, now)
			}
		}()
	}
	wg.Wait()
}
