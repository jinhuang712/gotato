package host_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
)

// A pause that names no Run is not lost between two Runs, though the store
// answers its reads slowly: the Run that follows begins with it, however short
// that Run is.
func TestASlowPauseBetweenTwoRunsIsNotLost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Store = testkit.AsStore(onRead{testkit.PartsOf(cfg.Store)}) })
	hold := newHold()
	f.SetBeforeDetach(hold.hook)
	done, first := f.pauseAndSteer(t, "other")
	if _, err := f.ResumeSession(ctx, f.id, first, "other"); err != nil {
		t.Fatal(err)
	}
	f.release()
	testkit.Receive(t, "the Run to settle", hold.reached)
	asked := make(chan struct{}, 8)
	f.SetBeforePause(func() { asked <- struct{}{} })
	paused := make(chan core.PauseState, 1)
	go func() {
		slow := context.WithValue(ctx, onReadKey{}, func() { time.Sleep(100 * time.Millisecond) })
		state, err := f.PauseSession(slow, f.id, "", "user")
		if err != nil {
			t.Errorf("PauseSession = %v, want the Run that follows paused", err)
		}
		paused <- state
	}()
	testkit.Receive(t, "the pause to find the ending Run", asked)
	close(hold.proceed)
	settled(t, done)
	state := <-paused
	if state.RunID == first || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("PauseSession = %+v, want the Run after %q paused", state, first)
	}
	if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
}
