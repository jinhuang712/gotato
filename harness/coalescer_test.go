package harness

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestCoalescerMergesBurstTriggers(t *testing.T) {
	t.Parallel()
	var c coalescer
	var wg sync.WaitGroup
	started := make(chan struct{})
	release := make(chan struct{})
	var runs atomic.Int32

	c.trigger(&wg, func() {
		if runs.Add(1) == 1 {
			close(started)
			<-release
		}
	})
	<-started
	for range 20 {
		c.trigger(&wg, func() { runs.Add(1) })
	}
	close(release)
	wg.Wait()

	if got := runs.Load(); got != 2 {
		t.Fatalf("coalescer ran %d times for burst, want 2", got)
	}
}
