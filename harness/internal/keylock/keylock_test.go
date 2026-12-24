package keylock

import (
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// A caller waits for the lock of its own key alone, and no lock outlasts its use.
func TestLocksHoldOneCallerForEachKey(t *testing.T) {
	t.Parallel()
	var locks Locks
	unlock := locks.Lock("a")
	locks.Lock("b")()

	var entered atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer locks.Lock("a")()
		entered.Store(true)
	}()
	testkit.Eventually(t, "the second to wait its turn", func() bool { return locks.Users("a") == 2 })
	if entered.Load() {
		t.Error("two callers hold the lock of one key")
	}
	unlock()
	<-done
	if !entered.Load() || len(locks.locks) != 0 {
		t.Errorf("entered = %t, and %d locks are kept that nobody uses", entered.Load(), len(locks.locks))
	}
}
