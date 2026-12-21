package harness

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestKeyedLockerSerializesSameKeyAndAllowsDistinctKeys(t *testing.T) {
	t.Parallel()
	var locks keyedLocker
	unlockA := locks.lock("a")
	bDone := make(chan struct{})
	go func() {
		defer close(bDone)
		unlockB := locks.lock("b")
		unlockB()
	}()
	<-bDone

	var secondEntered atomic.Bool
	a2Done := make(chan struct{})
	go func() {
		defer close(a2Done)
		unlockA2 := locks.lock("a")
		secondEntered.Store(true)
		unlockA2()
	}()
	if secondEntered.Load() {
		t.Fatal("second waiter acquired locked key early")
	}
	unlockA()
	<-a2Done

	locks.mu.Lock()
	remaining := len(locks.locks)
	locks.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("keyedLocker retained %d idle locks, want 0", remaining)
	}
}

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
