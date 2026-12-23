package host_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// TestDrainCommitsRunsAndReleasesClaims is the Phase 5 exit test: a drained
// instance commits its Runs and releases its Claims before it leaves. While
// it drains, its Liveness row says so, it takes no new Session, and another
// instance still waits for a Session it is using.
func TestDrainCommitsRunsAndReleasesClaims(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"memory", "file"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind)
			model := &gatedEcho{gate: make(chan struct{}), started: make(chan string, 8)}
			openGate := sync.OnceFunc(func() { close(model.gate) })
			a := instanceRunner(t, open(), "instance-a", model, steadyLiveness)
			t.Cleanup(openGate)
			b := instanceRunner(t, open(), "instance-b", testkit.EchoModel{}, host.Heartbeat{TTL: steadyLiveness.TTL, Wait: 100 * time.Millisecond})

			const runs = 3
			ids, results := startGatedRuns(t, ctx, a, model, runs)

			drained := make(chan error, 1)
			drainCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			go func() { drained <- a.Drain(drainCtx) }()
			testkit.Eventually(t, "the drain to begin", a.Draining)

			// The row says draining, so every instance can see it. Drain sets
			// its own flag first and then writes the row, so wait for the row.
			var state store.InstanceState
			testkit.Eventually(t, "the row to say it drains", func() bool {
				var err error
				state, err = open().Liveness.Instance(ctx, a.Instance())
				return err == nil && state.Alive && state.Draining
			})
			if !state.Alive || !state.Draining {
				t.Fatalf("instance-a while draining = %+v; want alive and draining", state)
			}
			// It takes no new Session: no new Run, and no new Claim.
			if _, err := a.Run(ctx, host.RunRequest{Prompt: "new"}); !errors.Is(err, host.ErrDraining) {
				t.Fatalf("a new Run while draining = %v, want ErrDraining", err)
			}
			// Creating or forking a Session writes the store and activates
			// nothing, so it still works.
			if _, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: "created-" + kind}); err != nil {
				t.Fatalf("a new Session while draining = %v", err)
			}
			if _, err := a.Fork(ctx, host.ForkRequest{SessionID: ids[0], NewID: "forked-" + kind}); err != nil {
				t.Fatalf("a fork while draining = %v", err)
			}
			other, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.Run(ctx, host.RunRequest{SessionID: other.ID, Prompt: "claim"}); err == nil {
				t.Fatal("a draining instance claimed a Session another instance holds")
			}
			// Another instance waits for a Session the draining one is using,
			// instead of taking it over mid-Run.
			if _, err := b.Run(ctx, host.RunRequest{SessionID: ids[0], Prompt: "meanwhile"}); !errors.Is(err, host.ErrBusy) {
				t.Fatalf("a Run on a Session the draining instance is using = %v, want busy", err)
			}

			openGate()
			if err := <-drained; err != nil {
				t.Fatalf("drain = %v", err)
			}
			for i := range runs {
				if err := <-results[i]; err != nil {
					t.Fatalf("Run %d = %v", i, err)
				}
			}

			// Every Run is committed, and its Claim released, before the
			// instance leaves: its row is still alive, yet another instance
			// claims each Session without waiting.
			checkCommittedAndReleased(t, ctx, open, ids)
			if state, err := open().Liveness.Instance(ctx, a.Instance()); err != nil || !state.Alive {
				t.Fatalf("instance-a after its drain = %+v, %v; want still alive", state, err)
			}
			for _, id := range ids {
				if _, err := b.Run(ctx, host.RunRequest{SessionID: id, Prompt: "next"}); err != nil {
					t.Fatalf("another instance after the drain = %v, want the Session at once", err)
				}
			}

			// It leaves: Close removes its row, and it writes nothing more.
			if err := a.Close(ctx); err != nil {
				t.Fatal(err)
			}
			if state, err := open().Liveness.Instance(ctx, a.Instance()); err != nil || state.Alive {
				t.Fatalf("instance-a after Close = %+v, %v; want not alive", state, err)
			}
		})
	}
}

// startGatedRuns creates runs Sessions on a and starts a Run on each, held
// at model's gate, and returns their IDs and the channels of their errors once
// every Run has started.
func startGatedRuns(t *testing.T, ctx context.Context, a *host.Runner, model *gatedEcho, runs int) ([]string, []chan error) {
	t.Helper()
	ids := make([]string, runs)
	results := make([]chan error, runs)
	for i := range runs {
		s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = s.ID
		results[i] = make(chan error, 1)
		go func() {
			result, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: fmt.Sprintf("p%d", i)})
			if err == nil && (result.Result.Status != core.RunStatusCompleted || result.Reconnect != nil) {
				err = fmt.Errorf("result = %+v, want completed and no reconnect", result)
			}
			results[i] <- err
		}()
	}
	for range runs {
		<-model.started
	}
	return ids, results
}

// checkCommittedAndReleased checks that the Session of each of ids holds its
// prompt, its reply and one completed Run, and that instance-a released it.
func checkCommittedAndReleased(t *testing.T, ctx context.Context, open func() store.Store, ids []string) {
	t.Helper()
	for i, id := range ids {
		view, err := store.View(ctx, open().Records, id)
		if err != nil {
			t.Fatal(err)
		}
		messages := view.Messages()
		if len(messages) != 2 || models.TextOf(messages[1]) != fmt.Sprintf("done: p%d", i) {
			t.Fatalf("Session %d = %d messages, want the prompt and its reply", i, len(messages))
		}
		if runs := view.Runs(); len(runs) != 1 || runs[0].Status != core.RunStatusCompleted {
			t.Fatalf("Session %d runs = %+v, want one completed", i, runs)
		}
		checkReleased(t, open(), id, "instance-a")
	}
}

// TestDrainDeadlineStopsRunsAndSaysReconnect: what a drain cannot finish by
// its deadline is stopped, saved and released, and each stopped Run returns
// with a reconnect hint only after every Run of the drain is released.
func TestDrainDeadlineStopsRunsAndSaysReconnect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	model := &gatedEcho{gate: make(chan struct{}), started: make(chan string, 8)}
	defer close(model.gate)
	a := instanceRunner(t, st, "instance-a", model, steadyLiveness)

	const runs = 2
	ids := make([]string, runs)
	for i := range runs {
		s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = s.ID
	}
	type outcome struct {
		result   host.RunResponse
		busyLeft []string
	}
	outcomes := make(chan outcome, runs)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Go(func() {
			result, _ := a.Run(ctx, host.RunRequest{SessionID: ids[i], Prompt: fmt.Sprintf("p%d", i)})
			// A stopped Run returns once every Session of the drain is
			// released.
			var busy []string
			for _, id := range ids {
				if loaded, err := st.Records.Load(ctx, id); err != nil || testkit.Held(loaded) {
					busy = append(busy, id)
				}
			}
			outcomes <- outcome{result: result, busyLeft: busy}
		})
	}
	for range runs {
		<-model.started
	}
	drainCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := a.Drain(drainCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain = %v, want its deadline", err)
	}
	wg.Wait()
	close(outcomes)
	for o := range outcomes {
		if o.result.Result.Status != core.RunStatusCanceled || o.result.Result.RunID == "" {
			t.Fatalf("a Run past the deadline = %+v, want a canceled Run", o.result.Result)
		}
		if o.result.Reconnect == nil || o.result.Reconnect.RetryAfterMS <= 0 {
			t.Fatalf("reconnect = %+v, want a delay", o.result.Reconnect)
		}
		if len(o.busyLeft) > 0 {
			t.Fatalf("a stopped Run returned while %v were still busy", o.busyLeft)
		}
	}
	for _, id := range ids {
		view, err := store.View(ctx, st.Records, id)
		if err != nil {
			t.Fatal(err)
		}
		if runs := view.Runs(); len(runs) != 1 || runs[0].Status != core.RunStatusCanceled {
			t.Fatalf("runs = %+v, want one canceled", runs)
		}
		checkReleased(t, st, id, "instance-a")
	}
}

func TestCapacityAndDrain(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	store := testkit.MemStore()
	runner, _ := host.New(host.Config{
		Store:    store,
		Profiles: registry(t, profile.AgentProfile{Name: "slow", Model: model}), DefaultAgent: "slow",
		Admitter: host.Limits{MaxActiveRuns: 1},
	})
	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = runner.Run(ctx, host.RunRequest{Prompt: "first"})
	}()
	testkit.Eventually(t, "one active Run", func() bool { return runner.ActiveRuns() == 1 })
	if _, err := runner.Run(ctx, host.RunRequest{Prompt: "second"}); !errors.Is(err, host.ErrCapacity) {
		t.Fatalf("capacity err = %v", err)
	}
	drainCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := runner.Drain(drainCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain err = %v, want deadline (run was canceled after grace)", err)
	}
	<-done
	if _, err := runner.Run(ctx, host.RunRequest{Prompt: "after"}); !errors.Is(err, host.ErrDraining) {
		t.Fatalf("after drain err = %v", err)
	}
}

func TestDrainCancelsQueuedRun(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, _ := host.New(host.Config{
		Store:    testkit.MemStore(),
		Profiles: registry(t, profile.AgentProfile{Name: "slow", Model: model}), DefaultAgent: "slow",
		Bounds: host.Bounds{Queue: host.QueuePolicyWait}, Admitter: host.Limits{MaxActiveRuns: 4},
	})
	ctx := context.Background()
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})

	go func() { _, _ = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"}) }()
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })

	queued := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "second"})
		queued <- result
	}()
	testkit.Eventually(t, "two active Runs", func() bool { return runner.ActiveRuns() == 2 })

	drainCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := runner.Drain(drainCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain err = %v, want deadline", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("drain waited %v for a queued run", elapsed)
	}
	select {
	case result := <-queued:
		if result.Result.Status != core.RunStatusCanceled {
			t.Fatalf("queued status = %q, want canceled", result.Result.Status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("drain left the queued run running")
	}
	close(block)
}

// Drain "finishes every Run in flight, saved and released", but
// only Runs are counted (inflight). A Compact (and a Notice, a SetToolActive, a
// Delete) holds the Session's Claim without being admitted, so Drain returns
// nil while it is still going; Close then removes the Liveness row and the
// compaction's own write is refused. A deploy loses the compaction it was
// asked to wait for.
func TestDrainMustWaitForACompactionInFlight(t *testing.T) {
	t.Parallel()
	store := newKindGate(testkit.MemStore(), core.EventKindCompactionEnded)
	hold := store.holds[core.EventKindCompactionEnded]
	runner := newRunnerOn(t, testkit.AsStore(store), profile.AgentProfile{Name: "a", Model: testkit.EchoModel{}}, noWarm)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"one", "two", "three"} {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: p}); err != nil {
			t.Fatal(err)
		}
	}
	compacted := make(chan error, 1)
	go func() {
		_, err := runner.Compact(ctx, s.ID, compaction.CompactConfig{KeepMessages: 1})
		compacted <- err
	}()
	waitChan(t, "the compaction's write", hold.entered)
	drained := make(chan error, 1)
	go func() { drained <- runner.Drain(ctx) }()
	select {
	case err := <-drained:
		loaded, loadErr := store.Load(ctx, s.ID)
		t.Errorf("Drain returned (%v) while a compaction still holds the Claim (busy=%v, load error %v)", err, testkit.Held(loaded), loadErr)
	case <-time.After(300 * time.Millisecond):
	}
	close(hold.proceed)
	if err := <-compacted; err != nil {
		t.Errorf("Compact = %v", err)
	}
}

// slowBeatStore holds every Liveness write while hold is set, until the
// write's context ends, as a slow store would.
type slowBeatStore struct {
	testkit.StoreParts

	hold atomic.Bool
}

func (s *slowBeatStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	if s.hold.Load() {
		<-ctx.Done()
		return ctx.Err()
	}
	return s.StoreParts.Beat(ctx, row, ttl)
}

// Drain says it drains before it writes the row, so a slow store does not
// leave a window in which Runs are admitted on an Instance the others already
// see leaving.
func TestDrainMarksDrainingBeforeTheRowIsWritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &slowBeatStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	a := instanceRunner(t, testkit.AsStore(store), "instance-a", testkit.EchoModel{}, host.Heartbeat{TTL: 3 * time.Second, Wait: time.Second})
	t.Cleanup(func() { store.hold.Store(false) })
	if _, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"}); err != nil {
		t.Fatal(err)
	}
	store.hold.Store(true)
	done := make(chan error, 1)
	go func() { done <- a.Drain(ctx) }()
	// The limit is under the Wait that gives the write up, so the Runner drains
	// before the write is over.
	if !testkit.Within(400*time.Millisecond, a.Draining) {
		t.Fatal("the Runner is not draining while the write of its row is on its way")
	}
	if _, err := a.Run(ctx, host.RunRequest{Prompt: "new"}); !errors.Is(err, host.ErrDraining) {
		t.Fatalf("a Run while the row is being written = %v, want ErrDraining", err)
	}
	store.hold.Store(false)
	if err := <-done; err == nil {
		t.Fatal("Drain reported no error though the write of its row never ended")
	}
}

// A draining Runner does not claim an idle Session for a compaction.
func TestCompactRefusesWhileDraining(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := instanceRunner(t, testkit.MemStore(), "instance-a", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = a.Compact(ctx, s.ID, compaction.CompactConfig{})
	if !errors.Is(err, host.ErrDraining) || !models.NotRun(err) {
		t.Fatalf("Compact while draining = %v, want ErrDraining, not run", err)
	}
}
