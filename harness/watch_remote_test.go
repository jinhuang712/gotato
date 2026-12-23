package harness

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// Multiple concurrent viewers on the same Session share a single ownership
// poller, transient store errors do not disconnect viewers, and moving the
// writer cancels mismatched viewers and stops the poller once all leave.
func TestRemoteWatchersSharePollerAndSurviveTransientErrors(t *testing.T) {
	t.Parallel()
	var polls atomic.Int32
	var state atomic.Int32 // 0: transient error, 1: still local "", 2: moved to pod-b
	w := newRemoteWatchers(t.Context(), 10*time.Millisecond, func(_ context.Context, _ string) (string, error) {
		polls.Add(1)
		switch state.Load() {
		case 0:
			return "", errors.New("db timeout")
		case 1:
			return "", nil
		default:
			return "http://pod-b", nil
		}
	})

	ctx1, cancel1 := context.WithCancel(t.Context())
	ctx2, cancel2 := context.WithCancel(t.Context())
	unwatch1 := w.watch("s1", "", cancel1)
	unwatch2 := w.watch("s1", "", cancel2)
	defer unwatch1()
	defer unwatch2()

	testkit.Eventually(t, "at least two error polls", func() bool { return polls.Load() >= 2 })
	if ctx1.Err() != nil || ctx2.Err() != nil {
		t.Fatal("transient poll error disconnected viewers")
	}

	w.mu.Lock()
	activeWatchers := len(w.sessions)
	w.mu.Unlock()
	if activeWatchers != 1 {
		t.Fatalf("active session watchers = %d, want 1 shared poller", activeWatchers)
	}

	state.Store(2)
	select {
	case <-ctx1.Done():
	case <-time.After(testkit.HangLimit):
		t.Fatal("viewer 1 was not notified when writer moved")
	}
	select {
	case <-ctx2.Done():
	case <-time.After(testkit.HangLimit):
		t.Fatal("viewer 2 was not notified when writer moved")
	}

	unwatch1()
	unwatch2()
	w.mu.Lock()
	left := len(w.sessions)
	w.mu.Unlock()
	if left != 0 {
		t.Fatalf("remaining watchers after unwatch = %d, want 0", left)
	}
}
