package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// slowLoad holds the first Load after hold is set until proceed closes.
type slowLoad struct {
	parts

	mu      sync.Mutex
	entered chan struct{}
	proceed chan struct{}
}

func (s *slowLoad) Load(ctx context.Context, id string) (record.Loaded, error) {
	s.mu.Lock()
	entered := s.entered
	s.entered = nil
	s.mu.Unlock()
	if entered != nil {
		close(entered)
		<-s.proceed
	}
	return s.parts.Load(ctx, id)
}

// A pause of a Run that is admitted and still loads its Session holds that Run
// once it starts, instead of finding no Run.
func TestAPauseReachesARunThatIsStarting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	slow := &slowLoad{parts: partsOf(memStore()), proceed: make(chan struct{})}
	p := newPausable(t, asStore(slow))
	entered := make(chan struct{})
	slow.mu.Lock()
	slow.entered = entered
	slow.mu.Unlock()
	done := p.run(ctx)
	waitChan(t, "the Run to load its Session", entered)

	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := p.PauseSession(short, p.id, "", "user"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("PauseSession past its ctx = %v, want its deadline", err)
	}
	paused := make(chan core.PauseState, 1)
	go func() {
		state, err := p.PauseSession(ctx, p.id, "", "user")
		if err != nil {
			t.Errorf("PauseSession of a Run that starts = %v", err)
		}
		paused <- state
	}()
	close(slow.proceed)
	state := <-paused
	p.release()
	waitFor(t, func() bool { now, err := p.PauseState(ctx, p.id); return err != nil || now.Waiting })
	if p.tool.Calls() != 0 {
		t.Fatal("the paused Run ran its Tool")
	}
	if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	if response := settled(t, done); response.Result.RunID != state.RunID || response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the Run = %+v, want %q completed", response.Result, state.RunID)
	}
}

// A resume that comes between two Runs releases the one that follows: no pause
// is left that its caller has lifted already.
func TestAResumeBetweenTwoRunsReleasesTheNext(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*host.Runner, func()){
		"still attached": (*host.Runner).SetBeforeDetach,
		"detached":       (*host.Runner).SetBeforeRelease,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0)
			hold := newHold()
			set(f.Runner, hold.hook)
			done, first := f.pauseAndSteer(t, "user")
			f.release()
			waitChan(t, "the Run to settle", hold.reached)
			resumed := make(chan error, 1)
			go func() {
				_, err := f.ResumeSession(context.Background(), f.id, first, "user")
				resumed <- err
			}()
			if name == "still attached" {
				if err := <-resumed; err != nil {
					t.Fatalf("ResumeSession = %v", err)
				}
				resumed <- nil
			}
			close(hold.proceed)
			if err := <-resumed; err != nil {
				t.Fatalf("ResumeSession = %v", err)
			}
			settled(t, done)
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
			if want := []string{"user:go", "user:steer", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
				t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
			}
		})
	}
}

// A pause that names no Run and comes while one is ending holds the Run that
// follows it, or finds none. One that names the ending Run is refused at once.
func TestAPauseOfARunThatIsEndingHoldsTheNext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, followed := range []bool{true, false} {
		t.Run(fmt.Sprintf("followed=%t", followed), func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0)
			hold := newHold()
			f.SetBeforeDetach(hold.hook)
			asked := make(chan struct{}, 8)
			f.SetBeforePause(func() { asked <- struct{}{} })
			var done chan host.RunResponse
			if followed {
				done, _ = f.pauseAndSteer(t)
			} else {
				done = f.start("go")
			}
			waitFor(t, func() bool { return f.model.Calls() == 1 })
			going, err := f.PauseState(ctx, f.id)
			if err != nil {
				t.Fatal(err)
			}
			f.release()
			waitChan(t, "the Run to settle", hold.reached)

			if _, err := f.PauseSession(ctx, f.id, going.RunID, "user"); !errors.Is(err, host.ErrNoRun) {
				t.Fatalf("PauseSession of the ending Run by its ID = %v, want ErrNoRun", err)
			}
			short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel()
			if _, err := f.PauseSession(short, f.id, "", "user"); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("PauseSession past its ctx = %v, want its deadline", err)
			}
			for len(asked) > 0 {
				<-asked
			}
			type answer struct {
				state core.PauseState
				err   error
			}
			paused := make(chan answer, 1)
			go func() {
				state, err := f.PauseSession(ctx, f.id, "", "user")
				paused <- answer{state, err}
			}()
			// The Run that follows may end before a pause that comes late.
			waitChan(t, "the pause to find the ending Run", asked)
			close(hold.proceed)
			got := <-paused
			settled(t, done)
			if !followed {
				if !errors.Is(got.err, host.ErrNoRun) {
					t.Fatalf("PauseSession with no Run to follow = %+v, %v; want ErrNoRun", got.state, got.err)
				}
				return
			}
			if got.err != nil || got.state.RunID == going.RunID || !slices.Equal(got.state.Keys, []string{"user"}) {
				t.Fatalf("PauseSession = %+v, %v; want the Run after %q paused", got.state, got.err, going.RunID)
			}
			if _, err := f.ResumeSession(ctx, f.id, got.state.RunID, "user"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
		})
	}
}

// A pause that names no Run is not lost between two Runs, though the store
// answers its reads slowly: the Run that follows begins with it, however short
// that Run is.
func TestASlowPauseBetweenTwoRunsIsNotLost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Store = asStore(onRead{partsOf(cfg.Store)}) })
	hold := newHold()
	f.SetBeforeDetach(hold.hook)
	done, first := f.pauseAndSteer(t, "other")
	if _, err := f.ResumeSession(ctx, f.id, first, "other"); err != nil {
		t.Fatal(err)
	}
	f.release()
	waitChan(t, "the Run to settle", hold.reached)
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
	waitChan(t, "the pause to find the ending Run", asked)
	close(hold.proceed)
	settled(t, done)
	state := <-paused
	if state.RunID == first || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("PauseSession = %+v, want the Run after %q paused", state, first)
	}
	if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
}

// Another Run that waits for the Session goes before the Run that follows a
// paused one. The keys of that following Run are released all the while it
// waits: a resume is not lost to the Run going in between, and nothing is left
// paused that its caller has lifted.
func TestAResumeReachesARunThatWaitsBehindAnother(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, when := range []string{"before the other Run", "during the other Run"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
			hold, other := newHold(), newHold()
			f.SetBeforeRelease(hold.hook)
			f.onCall = func(call int) error {
				if call == 2 {
					other.hook()
				}
				return nil
			}
			sub, err := f.SubscribeInstance(ctx)
			if err != nil {
				t.Fatal(err)
			}
			events := testkit.RecordSubscription(sub)
			done, first := f.pauseAndSteer(t, "user")
			waiting := f.start("other")
			if !events.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
				t.Fatal("the other Run does not wait for the Session")
			}
			resume := func() {
				t.Helper()
				ctx, cancel := context.WithTimeout(ctx, time.Second)
				defer cancel()
				if state, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil || state.RunID != "" {
					t.Errorf("ResumeSession of the Run that is over = %+v, %v; want its key released and no Run", state, err)
				}
				if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
					t.Errorf("a second ResumeSession = %v, want ErrNoRun", err)
				}
			}
			f.release()
			waitChan(t, "the paused Run to be over", hold.reached)
			if when == "before the other Run" {
				resume()
			}
			close(hold.proceed)
			waitChan(t, "the other Run to call the model", other.reached)
			if when == "during the other Run" {
				resume()
			}
			close(other.proceed)
			settled(t, done)
			if response := settled(t, waiting); response.Result.Status != core.RunStatusCompleted {
				t.Fatalf("the other Run = %+v, want completed", response.Result)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
			want := []string{"user:go", "user:other", "assistant:answer", "user:steer", "assistant:answer"}
			if got := transcriptOf(t, f.Runner, f.id); !equal(got, want) {
				t.Fatalf("transcript = %v, want %v", got, want)
			}
		})
	}
}

// A resume that comes at any moment of the change from one Run to the next, with
// another Run between them, releases its key: no following Run stays paused.
func TestAResumeIsNeverLost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := range 40 {
		f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
		done, first := f.pauseAndSteer(t, "user")
		waiting := f.start("other")
		f.release()
		time.Sleep(time.Duration(i) * 50 * time.Microsecond)
		if _, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil {
			t.Fatalf("round %d: ResumeSession = %v", i, err)
		}
		settled(t, done)
		settled(t, waiting)
		waitFor(t, func() bool { return f.ActiveRuns() == 0 })
		if f.model.Calls() != 3 {
			t.Fatalf("round %d: %d model calls, want one for each of the 3 Runs", i, f.model.Calls())
		}
	}
}

// An abort that names a Run comes too late once that Run has settled, though its
// live Session is still attached: it says so, and leaves the messages of the Run,
// and the pause of the one that follows with them, alone.
func TestAnAbortOfASettledRunLeavesTheNextAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	hold := newHold()
	f.SetBeforeDetach(hold.hook)
	done, first := f.pauseAndSteer(t, "user")
	f.release()
	waitChan(t, "the Run to settle", hold.reached)
	if err := f.AbortSession(ctx, f.id, host.AbortRun(first)); !errors.Is(err, host.ErrNoRun) {
		t.Errorf("AbortRun of the settled Run = %v, want ErrNoRun", err)
	}
	close(hold.proceed)
	settled(t, done)
	state := f.awaitWaiting(t)
	if state.RunID == first || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("the Run that follows %q = %+v, want paused", first, state)
	}
	if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// A pause that names no Run holds the Run that goes next, also when it comes as
// one ends and another request's Run goes before the one that follows it.
func TestAPauseBetweenTwoRunsHoldsTheOneThatGoesNext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, set := range map[string]func(*host.Runner, func()){
		"still attached": (*host.Runner).SetBeforeDetach,
		"detached":       (*host.Runner).SetBeforeRelease,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
			hold, other := newHold(), newHold()
			f.onCall = func(call int) error {
				if call == 2 {
					other.hook()
				}
				return nil
			}
			set(f.Runner, hold.hook)
			sub, err := f.SubscribeInstance(ctx)
			if err != nil {
				t.Fatal(err)
			}
			events := testkit.RecordSubscription(sub)
			done, _ := f.pauseAndSteer(t)
			waiting := f.start("other")
			if !events.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
				t.Fatal("the other Run does not wait for the Session")
			}
			f.release()
			waitChan(t, "the Run to settle", hold.reached)
			short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel()
			if _, err := f.PauseSession(short, f.id, "", "user"); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("PauseSession past its ctx = %v, want its deadline", err)
			}
			paused := make(chan core.PauseState, 1)
			go func() {
				state, err := f.PauseSession(ctx, f.id, "", "user")
				if err != nil {
					t.Errorf("PauseSession = %v", err)
				}
				paused <- state
			}()
			// The call is on its way: it looked for a Run before the next one goes.
			time.Sleep(20 * time.Millisecond)
			close(hold.proceed)
			state := <-paused
			close(other.proceed)
			if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
				t.Fatal(err)
			}
			settled(t, done)
			if response := settled(t, waiting); response.Result.RunID != state.RunID || response.Result.Status != core.RunStatusCompleted {
				t.Errorf("the pause held %q, want the Run that went next, %+v", state.RunID, response.Result)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
		})
	}
}

// A Run that ends while a call for the pause of the Session reads the store is
// not the one it answers for: another request's Run goes by then, and the one
// that follows the first is still to come.
func TestAPauseCallAnswersForTheRunGoingAfterItsRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) {
		cfg.Bounds.Queue, cfg.Store = host.QueuePolicyWait, asStore(onRead{partsOf(cfg.Store)})
	})
	read, other := newHold(), newHold()
	f.onCall = func(call int) error {
		if call == 2 {
			other.hook()
		}
		return nil
	}
	sub, err := f.SubscribeInstance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events := testkit.RecordSubscription(sub)
	done, first := f.pauseAndSteer(t, "user")
	waiting := f.start("other")
	if !events.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
		t.Fatal("the other Run does not wait for the Session")
	}
	answered := make(chan core.PauseState, 1)
	go func() {
		state, err := f.PauseState(context.WithValue(ctx, onReadKey{}, read.hook), f.id)
		if err != nil {
			t.Errorf("PauseState = %v", err)
		}
		answered <- state
	}()
	waitChan(t, "the call to read the store", read.reached)
	f.release()
	settled(t, done)
	waitChan(t, "the other Run to call the model", other.reached)
	close(read.proceed)
	var state core.PauseState
	select {
	case state = <-answered:
	case <-time.After(2 * time.Second):
		t.Error("PauseState waits for a Run that waits itself")
	}
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil {
		t.Error(err)
	}
	close(other.proceed)
	if response := settled(t, waiting); response.Result.RunID != state.RunID || len(state.Keys) != 0 {
		t.Errorf("PauseState = %+v, want the Run going, %q, not paused", state, response.Result.RunID)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
}
