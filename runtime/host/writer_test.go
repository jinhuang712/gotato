package host_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

var fastLiveness = host.Heartbeat{TTL: 150 * time.Millisecond, Wait: 3 * time.Second}

func TestIdleSessionMovesToAnyInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	a := instanceRunner(t, store, "instance-a", testkit.EchoModel{}, steadyLiveness)
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	for i, runner := range []*host.Runner{a, b, a} {
		began := time.Now()
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: fmt.Sprintf("p%d", i)}); err != nil {
			t.Fatal(err)
		}
		// The holder is alive but idle, so nothing waits.
		if waited := time.Since(began); waited > steadyLiveness.Wait/2 {
			t.Fatalf("Run %d waited %v for an idle Session", i, waited)
		}
	}
	view, err := b.Record(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if claim := claimOf(t, store, s.ID); !isInstance(claim.Instance, "instance-a") || claim.Epoch != 3 {
		t.Fatalf("claim = %+v, want instance-a at epoch 3", claim)
	}
	if got := len(view.Messages); got != 6 {
		t.Fatalf("messages = %d, want 6", got)
	}
}

func TestBusyElsewhereWaitsThenRefuses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	held := &gateModel{gate: make(chan struct{}), started: make(chan struct{})}
	a := instanceRunner(t, store, "instance-a", held, steadyLiveness)
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, host.Heartbeat{TTL: steadyLiveness.TTL, Wait: 200 * time.Millisecond})
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "slow"})
		done <- err
	}()
	<-held.started

	began := time.Now()
	_, err = b.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "meanwhile"})
	if !errors.Is(err, host.ErrBusy) {
		t.Fatalf("a Run on a Session running elsewhere = %v, want busy", err)
	}
	var runtimeErr *models.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Details["retry_after_ms"] == "" {
		t.Fatalf("busy error = %+v, want a retry_after_ms", runtimeErr)
	}
	if wait, ok := host.RetryAfterOf(err); !ok || wait != 200*time.Millisecond {
		t.Fatalf("RetryAfterOf = %v, %v; want the wait of the heartbeat", wait, ok)
	}
	if waited := time.Since(began); waited < 150*time.Millisecond {
		t.Fatalf("refused after %v, want a wait first", waited)
	}

	// Released within the wait, the other instance goes on.
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(held.gate)
	}()
	b2 := instanceRunner(t, store, "instance-c", testkit.EchoModel{}, steadyLiveness)
	if _, err := b2.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "after"}); err != nil {
		t.Fatalf("a Run that waited for the holder's Run = %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	view, err := a.Record(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, 0, 4)
	for _, m := range view.Messages {
		texts = append(texts, models.TextOf(m))
	}
	if strings.Join(texts, ",") != "slow,released,after,echo: after" {
		t.Fatalf("transcript = %v; the refused Run must leave nothing", texts)
	}
}

// pausableStore stops renewing Liveness rows while paused, as a frozen or
// cut-off instance would.
type pausableStore struct {
	testkit.StoreParts

	paused atomic.Bool
}

func (s *pausableStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	if s.paused.Load() {
		return errors.New("store unreachable")
	}
	return s.StoreParts.Beat(ctx, row, ttl)
}

func TestLapsedHeartbeatFencesLateWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	backing := testkit.MemStore()
	paused := &pausableStore{StoreParts: testkit.PartsOf(backing)}
	model := testkit.NewFakeModel(testkit.Text("hi"))
	a := instanceRunner(t, testkit.AsStore(paused), "instance-a", model, fastLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	paused.paused.Store(true)
	time.Sleep(2 * fastLiveness.TTL)

	// instance-a cannot show its row is alive: it writes nothing and never
	// calls the model.
	if _, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "late"}); !models.IsCode(err, models.CodeConflict) {
		t.Fatalf("a Run after the row lapsed = %v, want a conflict", err)
	}
	if len(model.Requests()) != 0 {
		t.Fatalf("the model was called %d times after the row lapsed", len(model.Requests()))
	}
	// Its row has expired, so another instance takes the Session at once.
	b := instanceRunner(t, backing, "instance-b", testkit.EchoModel{}, steadyLiveness)
	if _, err := b.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "taken over"}); err != nil {
		t.Fatal(err)
	}
}

var errKilled = errors.New("the instance was killed")

// killableCluster is the instances of clusterSize over one store, of which a
// test kills the last. Their models count the calls that came from an instance
// that did not hold the Session.
type killableCluster struct {
	open              func() store.Store
	runners           []*host.Runner
	stores            []*killableStore
	violations, calls atomic.Int64
}

const clusterSize = 3

// newKillableCluster opens the store of kind, and has start build instance i.
func newKillableCluster(t *testing.T, kind string, start func(i int, st store.Store, model ownerModel) *host.Runner) *killableCluster {
	t.Helper()
	c := &killableCluster{open: sharedStores(t, kind)}
	for i := range clusterSize {
		st := &killableStore{StoreParts: testkit.PartsOf(c.open())}
		model := ownerModel{instance: fmt.Sprintf("instance-%d", i), store: c.open(), dead: &st.dead, violations: &c.violations, calls: &c.calls}
		c.stores = append(c.stores, st)
		c.runners = append(c.runners, start(i, testkit.AsStore(st), model))
	}
	return c
}

// kill has every write and model call of the last instance fail from now on.
func (c *killableCluster) kill() { c.stores[clusterSize-1].dead.Store(true) }

// hadOneWriter checks that no instance called the model for a Session it did
// not hold.
func (c *killableCluster) hadOneWriter(t *testing.T) {
	t.Helper()
	if n := c.violations.Load(); n != 0 {
		t.Fatalf("%d of %d model calls came from an instance that did not hold the Session", n, c.calls.Load())
	}
}

// TestManyInstancesOneWriter checks the goal "One owner across instances":
// several instances over one store take concurrent prompts for the same
// Sessions, sent to random instances, and one instance is killed partway. Every
// completed Run's prompt lands once, followed by its reply; nothing is
// duplicated or interleaved; and no instance calls the model for a Session it
// does not hold.
func TestManyInstancesOneWriter(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"memory", "file"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			cluster := newKillableCluster(t, kind, func(i int, st store.Store, model ownerModel) *host.Runner {
				// Only the instance that is killed has a row that must expire;
				// the others must not lapse on a late renewal.
				liveness := steadyLiveness
				if i == clusterSize-1 {
					liveness = fastLiveness
				}
				return instanceRunner(t, st, model.instance, model, liveness)
			})
			ids := createSessions(t, ctx, cluster.runners[0], 2)

			type outcome struct {
				prompt, session string
				err             error
			}
			outcomes := make(chan outcome, 64)
			var wg sync.WaitGroup
			for worker := range 6 {
				wg.Go(func() {
					random := rand.New(rand.NewPCG(uint64(worker), 7))
					for k := range 5 {
						id := ids[random.IntN(len(ids))]
						prompt := fmt.Sprintf("%s/p-%d-%d", id, worker, k)
						runner := cluster.runners[random.IntN(clusterSize)]
						_, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt})
						outcomes <- outcome{prompt: prompt, session: id, err: err}
					}
				})
			}
			time.Sleep(20 * time.Millisecond)
			cluster.kill()
			wg.Wait()
			close(outcomes)

			completed := map[string]bool{}
			failures := map[string]int{}
			for o := range outcomes {
				if o.err == nil {
					completed[o.prompt] = true
					continue
				}
				var runtimeErr *models.RuntimeError
				switch {
				case errors.As(o.err, &runtimeErr):
					failures[string(runtimeErr.Code)]++
				default:
					failures[o.err.Error()]++
				}
			}
			t.Logf("failures: %v", failures)
			if len(completed) == 0 {
				t.Fatal("no Run completed")
			}
			cluster.hadOneWriter(t)
			seen := landedPrompts(t, ctx, cluster.open, ids, completed)
			for prompt, n := range seen {
				if n > 1 {
					t.Fatalf("prompt %q landed %d times", prompt, n)
				}
			}
			for prompt := range completed {
				if seen[prompt] != 1 {
					t.Fatalf("completed prompt %q landed %d times", prompt, seen[prompt])
				}
			}
			t.Logf("%d of 30 Runs completed, %d model calls, one instance killed", len(completed), cluster.calls.Load())
		})
	}
}

// createSessions creates n Sessions of the echo Agent on runner, and returns
// their IDs.
func createSessions(t *testing.T, ctx context.Context, runner *host.Runner, n int) []string {
	t.Helper()
	var ids []string
	for range n {
		s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	return ids
}

// landedPrompts counts how many times each prompt landed in the Sessions ids
// of the store open opens, and checks that the reply to each completed prompt follows it.
func landedPrompts(t *testing.T, ctx context.Context, open func() store.Store, ids []string, completed map[string]bool) map[string]int {
	t.Helper()
	seen := map[string]int{}
	for _, id := range ids {
		view, err := store.View(ctx, open().Records, id)
		if err != nil {
			t.Fatal(err)
		}
		messages := view.Messages()
		for i, message := range messages {
			if message.Role != models.RoleUser {
				continue
			}
			prompt := models.TextOf(message)
			seen[prompt]++
			if !completed[prompt] {
				continue
			}
			if i+1 >= len(messages) || !strings.HasSuffix(models.TextOf(messages[i+1]), ": "+prompt) {
				t.Fatalf("the reply to %q does not follow it", prompt)
			}
		}
	}
	return seen
}

// TestClosedRunnerNeverBeatsAgain: after Close removes its row, a Runner
// writes nothing, so its row never comes back.
func TestClosedRunnerNeverBeatsAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	a := instanceRunner(t, store, "instance-a", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "late"}); err == nil {
		t.Fatal("a closed Runner ran")
	}
	if _, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: "after-close"}); err == nil || errors.Is(err, host.ErrSessionExists) {
		t.Fatalf("a closed Runner creating a Session = %v, want a refusal that is not ErrSessionExists", err)
	}
	if state, err := store.Liveness.Instance(ctx, a.Instance()); err != nil || state.Alive {
		t.Fatalf("instance-a after Close and a late write = %+v, %v; want not alive", state, err)
	}
	if err := a.Close(ctx); err != nil {
		t.Fatalf("a second Close = %v", err)
	}
}

// TestTwoInstancesOpenOneIdleSessionAtOnce: when the instance that holds an
// idle Session and another one open it at the same time, one of them runs
// first and the other waits for it. Neither fails with a conflict.
//
// The Liveness TTL is long here. A Runner refuses a write once its last
// renewal is older than 4/5 of the TTL (Runner.guard), which is right, and
// with fastLiveness's 150 ms that is 120 ms: a renewal tick that a loaded
// machine runs 40 to 80 ms late, with the file store's disk writes, passes
// it, and a Run then fails with "liveness row may have expired". This test
// is about two Instances opening a Session, not about liveness lapsing, which
// the tests that use fastLiveness cover.
func TestTwoInstancesOpenOneIdleSessionAtOnce(t *testing.T) {
	t.Parallel()
	liveness := host.Heartbeat{TTL: 3 * time.Second, Wait: 5 * time.Second}
	for _, kind := range []struct {
		name   string
		rounds int
	}{{"memory", 50}, {"file", 15}} {
		t.Run(kind.name, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind.name)
			a := instanceRunner(t, open(), "instance-a", testkit.EchoModel{}, liveness)
			b := instanceRunner(t, open(), "instance-b", testkit.EchoModel{}, liveness)
			s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"}); err != nil {
				t.Fatal(err)
			}
			var failed []error
			for round := range kind.rounds {
				errs := make(chan error, 2)
				for _, runner := range []*host.Runner{a, b} {
					go func() {
						_, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: fmt.Sprintf("%s-%d", runner.Instance(), round)})
						errs <- err
					}()
				}
				for range 2 {
					if err := <-errs; err != nil {
						failed = append(failed, err)
					}
				}
			}
			if len(failed) > 0 {
				t.Fatalf("%d of %d Runs failed, first: %v", len(failed), 2*kind.rounds, failed[0])
			}
			view, err := store.View(ctx, open().Records, s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := len(view.Messages()), 2+4*kind.rounds; got != want {
				t.Fatalf("messages = %d, want %d", got, want)
			}
		})
	}
}

// Only a refusal that names a wait has one, and a wait of nothing is none.
func TestRetryAfterOfReadsOnlyAWaitThatIsThere(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"no error":       nil,
		"another error":  errors.New("x"),
		"no wait":        host.ErrBusy,
		"a wait of zero": &models.RuntimeError{Code: models.CodeBusy, Details: map[string]string{"retry_after_ms": "0"}},
		"no number":      &models.RuntimeError{Code: models.CodeBusy, Details: map[string]string{"retry_after_ms": "soon"}},
	} {
		if wait, ok := host.RetryAfterOf(err); ok || wait != 0 {
			t.Errorf("%s: RetryAfterOf = %v, %v; want none", name, wait, ok)
		}
	}
}
