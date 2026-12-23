package host_test

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

func benchHeap() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapInuse
}

// warmedRunner returns a Runner over a new store in which sessions Sessions of
// messages Messages each (about 200 bytes, distinct in every Session) have each
// run once. With ttl negative a Run keeps nothing in memory.
func warmedRunner(b *testing.B, sessions, messages int, ttl time.Duration) *host.Runner {
	b.Helper()
	ctx := context.Background()
	runner, err := host.New(host.Config{
		Store: testkit.MemStore(), Profiles: registry(b, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
		Warm: host.WarmPolicy{TTL: ttl, NoIdleCompaction: true},
	})
	if err != nil {
		b.Fatal(err)
	}
	for i := range sessions {
		history := make([]models.Message, messages)
		for m := range history {
			text := fmt.Sprintf("session %d message %d ", i, m) + strings.Repeat("x", 180)
			if m%2 == 0 {
				history[m] = models.UserMessage(text)
			} else {
				history[m] = models.AssistantMessage(text)
			}
		}
		created, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", Messages: history})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: created.ID, Prompt: "go"}); err != nil {
			b.Fatal(err)
		}
	}
	return runner
}

// BenchmarkWarmSessionFootprint measures B8 for the warm Session: the heap
// a warm copy holds, per Session, with a history of 10, 100 and 1,000
// Messages. It builds 100 Sessions that have each run once, twice: once with
// each Session kept warm, and once with none kept. What the Runner and the
// store hold is the same in both, so the difference is the warm copies.
//
//	go test -run '^$' -bench WarmSessionFootprint -benchtime 1x ./service
func BenchmarkWarmSessionFootprint(b *testing.B) {
	const sessions = 100
	for _, messages := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("messages=%d", messages), func(b *testing.B) {
			for range b.N {
				coldHeap := func() uint64 {
					base := benchHeap()
					cold := warmedRunner(b, sessions, messages, -1)
					heap := benchHeap() - base
					runtime.KeepAlive(cold)
					return heap
				}()
				base := benchHeap()
				warm := warmedRunner(b, sessions, messages, 0)
				if warm.WarmSessions() != sessions {
					b.Fatalf("warm Sessions = %d, want %d", warm.WarmSessions(), sessions)
				}
				warmHeap := benchHeap() - base
				runtime.KeepAlive(warm)
				b.ReportMetric(float64(warmHeap-coldHeap)/sessions, "warm-heap-B/session")
				b.ReportMetric(float64(coldHeap)/sessions, "store-and-runner-B/session")
			}
		})
	}
}

// The warm Sessions of an Instance are bounded by Admission.MaxWarmSessions:
// when one more would pass it, the longest-idle one leaves memory, evicted.
func TestMaxWarmSessionsEvictsTheOldestIdle(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	runner, err := host.New(host.WithClock(host.Config{
		Store: testkit.MemStore(), Instance: "a",
		Bounds:   host.Bounds{MaxWarmSessions: 2},
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo", Warm: host.WarmPolicy{NoIdleCompaction: true},
	}, clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	instance := instanceRecorder(t, runner)

	first := runOn(t, runner, "", "one")
	clock.Advance(time.Minute)
	second := runOn(t, runner, "", "two")
	clock.Advance(time.Minute)
	if runner.WarmSessions() != 2 {
		t.Fatalf("WarmSessions = %d, want 2", runner.WarmSessions())
	}
	third := runOn(t, runner, "", "three")
	if runner.WarmSessions() != 2 {
		t.Fatalf("WarmSessions = %d after a third Session went idle, want the limit of 2", runner.WarmSessions())
	}
	testkit.Eventually(t, "an eviction", func() bool { return len(evictedIDs(t, instance)) >= 1 })
	if got := evictedIDs(t, instance); !slices.Equal(got, []string{first.SessionID}) {
		t.Fatalf("evicted %v, want the longest-idle Session %q (not %q or %q)", got, first.SessionID, second.SessionID, third.SessionID)
	}
}

// Warm memory has a default bound: a Runner with the zero Admission does not
// keep every Session of the hour for ever.
func TestWarmSessionsHaveADefaultBound(t *testing.T) {
	t.Parallel()
	runner, err := host.New(host.Config{
		Store:    testkit.MemStore(),
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := runner.WarmLimit(); got != host.DefaultMaxWarmSessions || got <= 0 {
		t.Fatalf("MaxWarmSessions = %d, want the default %d", got, host.DefaultMaxWarmSessions)
	}
}

// guarded refuses the callers whose ctx carries stranger{}, the way a store
// wrapper of an embedding application answers a caller it does not authorize.
type guarded struct{ testkit.StoreParts }

func (g guarded) Load(ctx context.Context, id string) (record.Loaded, error) {
	if refused(ctx) {
		return record.Loaded{}, record.ErrNotFound
	}
	return g.StoreParts.Load(ctx, id)
}

func (g guarded) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if refused(ctx) {
		return nil, record.ErrNotFound
	}
	return g.StoreParts.Log(ctx, id, after, limit)
}

// a caller the Store refuses must change nothing. Compact, Notice
// and Run reach the warm copy before they reach the Store: the refused caller
// is answered not_found, and the owner's warm Session is dropped
// ("taken_over") all the same.
func TestRefusedCallerDoesNotEvictTheWarmSession(t *testing.T) {
	t.Parallel()
	calls := map[string]func(ctx context.Context, r *host.Runner, id string) error{
		"compact": func(ctx context.Context, r *host.Runner, id string) error {
			_, err := r.Compact(ctx, id, compaction.CompactConfig{})
			return err
		},
		"notice": func(ctx context.Context, r *host.Runner, id string) error {
			_, err := r.Notice(ctx, host.NoticeRequest{SessionID: id, Kind: "k", Text: "t"})
			return err
		},
		"run": func(ctx context.Context, r *host.Runner, id string) error {
			_, err := r.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hi"})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			runner := newRunnerOn(t, testkit.AsStore(guarded{testkit.PartsOf(testkit.MemStore())}), profile.AgentProfile{Name: "a", Model: testkit.EchoModel{}})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hello"}); err != nil {
				t.Fatal(err)
			}
			if runner.WarmSessions() != 1 {
				t.Fatalf("warm sessions = %d, want 1 after the owner's Run", runner.WarmSessions())
			}
			err = call(context.WithValue(ctx, stranger{}, true), runner, s.ID)
			if !models.IsCode(err, models.CodeNotFound) {
				t.Fatalf("refused caller got %v, want not_found", err)
			}
			if got := runner.WarmSessions(); got != 1 {
				t.Errorf("warm sessions = %d after a refused %s, want 1: the refused caller evicted the owner's copy", got, name)
			}
		})
	}
}

// limitedInstance is an Instance over store that keeps at most limit Sessions,
// warm ones included, and queues a Run on a busy Session.
func limitedInstance(t *testing.T, st store.Store, clock host.Clock, model models.Model, limit int) *host.Runner {
	t.Helper()
	runner, err := host.New(host.WithClock(host.Config{
		Store: st, Instance: "a",
		Bounds:   host.Bounds{MaxActiveSessions: limit, Queue: host.QueuePolicyWait},
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo", Warm: host.WarmPolicy{NoIdleCompaction: true},
	}, clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

// drain empties a channel of the model's started prompts.
func drain(started chan string) {
	for len(started) > 0 {
		<-started
	}
}

// evictedIDs returns the Sessions the recorder saw leave memory as evicted, in
// order.
func evictedIDs(t *testing.T, rec *testkit.EventRecorder) []string {
	t.Helper()
	var out []string
	for _, event := range rec.OfKind(core.EventKindSessionUnloaded) {
		unloaded, ok := event.(core.SessionUnloaded)
		if !ok {
			t.Fatalf("event = %T, want core.SessionUnloaded", event)
		}
		if unloaded.Why == "evicted" {
			out = append(out, string(unloaded.SessionID))
		}
	}
	return out
}

// The Phase 8 exit test for the memory limit: warm Sessions count toward
// MaxActiveSessions. At the limit a new Run evicts the longest-idle warm
// Session and runs; it is refused as not run only when every Session is
// running a Run.
func TestMemoryLimitEvictsTheLongestIdleWarmSessionAndRefusesOnlyWhenAllRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clock := newFakeClock()
	model := &gatedEcho{gate: make(chan struct{}), started: make(chan string, 8)}
	runner := limitedInstance(t, testkit.MemStore(), clock, model, 2)
	instance := instanceRecorder(t, runner)

	// Two Sessions run and idle, one after the other: the first idles longest.
	close(model.gate)
	first := runOn(t, runner, "", "one")
	clock.Advance(time.Minute)
	second := runOn(t, runner, "", "two")
	clock.Advance(time.Minute)
	if runner.WarmSessions() != 2 {
		t.Fatalf("WarmSessions = %d, want 2", runner.WarmSessions())
	}

	// The instance is full of warm Sessions, and a new Run still runs.
	third := runOn(t, runner, "", "three")
	if got := awaitUnloads(t, instance, 1); !slices.Equal(got, []string{"evicted"}) {
		t.Fatalf("session_unloaded = %v, want [evicted]", got)
	}
	// The Instance stream is delivered after the Run returns.
	testkit.Eventually(t, "an eviction", func() bool { return len(evictedIDs(t, instance)) >= 1 })
	if got := evictedIDs(t, instance); !slices.Equal(got, []string{first.SessionID}) {
		t.Fatalf("evicted %v, want the longest-idle Session %q", got, first.SessionID)
	}
	if runner.WarmSessions() != 2 {
		t.Fatalf("WarmSessions = %d, want the second and the third", runner.WarmSessions())
	}

	// Every Session runs: hold the two Runs at the model.
	drain(model.started)
	model.gate = make(chan struct{})
	done := make(chan error, 2)
	for _, id := range []string{second.SessionID, third.SessionID} {
		go func() {
			_, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "again"})
			done <- err
		}()
	}
	for range 2 {
		select {
		case <-model.started:
		case <-time.After(5 * time.Second):
			t.Fatal("the model was not called twice")
		}
	}
	for _, request := range []host.RunRequest{{Prompt: "four"}, {SessionID: first.SessionID, Prompt: "wake"}} {
		_, err := runner.Run(ctx, request)
		if !models.IsCode(err, host.CodeOverloaded) || !models.NotRun(err) || !models.Retryable(err) {
			t.Fatalf("Run %+v with every Session running: %v, want overloaded, not run, retryable", request, err)
		}
	}
	close(model.gate)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// A running Session is never evicted: with one running and one warm, a new Run
// evicts the warm one.
func TestMemoryLimitNeverEvictsARunningSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clock := newFakeClock()
	model := &gatedEcho{gate: make(chan struct{}), started: make(chan string, 8)}
	runner := limitedInstance(t, testkit.MemStore(), clock, model, 2)
	instance := instanceRecorder(t, runner)
	close(model.gate)
	idle := runOn(t, runner, "", "idle")
	drain(model.started)
	model.gate = make(chan struct{})
	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{Prompt: "busy"})
		done <- result
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the busy Run did not start")
	}
	// The busy Session and the idle one fill the instance.
	if runner.WarmSessions() != 1 || runner.ActiveSessions() != 1 {
		t.Fatalf("warm %d, active %d, want 1 and 1", runner.WarmSessions(), runner.ActiveSessions())
	}
	go func() { close(model.gate) }()
	runOn(t, runner, "", "new")
	busy := <-done
	if busy.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the running Session ended %+v", busy.Result)
	}
	// The Instance stream is delivered after the Run returns.
	testkit.Eventually(t, "an eviction", func() bool { return len(evictedIDs(t, instance)) >= 1 })
	if got := evictedIDs(t, instance); !slices.Equal(got, []string{idle.SessionID}) {
		t.Fatalf("evicted %v, want only the idle Session %q", got, idle.SessionID)
	}
}

// Eviction takes the Session idle longest, where a Run restarts the clock.
func TestMemoryLimitEvictsInOrderOfIdleTime(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	runner := limitedInstance(t, testkit.MemStore(), clock, testkit.EchoModel{}, 3)
	instance := instanceRecorder(t, runner)

	var ids []string
	for _, prompt := range []string{"a", "b", "c"} {
		ids = append(ids, runOn(t, runner, "", prompt).SessionID)
		clock.Advance(time.Minute)
	}
	// Touching the first makes the second the longest-idle.
	runOn(t, runner, ids[0], "again")
	clock.Advance(time.Minute)
	runOn(t, runner, "", "d")
	clock.Advance(time.Minute)
	runOn(t, runner, "", "e")

	testkit.Eventually(t, "two evictions", func() bool { return len(evictedIDs(t, instance)) >= 2 })
	if want, got := []string{ids[1], ids[2]}, evictedIDs(t, instance); !slices.Equal(got, want) {
		t.Fatalf("evicted %v, want %v (longest idle first)", got, want)
	}
	if runner.WarmSessions() != 3 {
		t.Fatalf("WarmSessions = %d, want 3", runner.WarmSessions())
	}
}

// An evicted Session loses nothing: its next Run loads it from the store, and
// its timers are gone with it.
func TestEvictedSessionReloadsFromTheStore(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := limitedInstance(t, testkit.AsStore(store), clock, testkit.EchoModel{}, 1)

	first := runOn(t, runner, "", "one")
	second := runOn(t, runner, "", "two")
	if clock.Pending() != 1 {
		t.Fatalf("%d timers pending, want the TTL timer of the one warm Session", clock.Pending())
	}
	loads := store.Loads()
	again := runOn(t, runner, first.SessionID, "three")
	if store.Loads() != loads+1 {
		t.Fatalf("loads = %d, want one more than %d", store.Loads(), loads)
	}
	if again.Messages != 4 {
		t.Fatalf("the reloaded Session has %d messages, want 4", again.Messages)
	}
	if runner.WarmSessions() != 1 || clock.Pending() != 1 {
		t.Fatalf("warm %d, timers %d, want 1 and 1", runner.WarmSessions(), clock.Pending())
	}
	// The other Session is still whole in the store.
	if got := runOn(t, runner, second.SessionID, "four"); got.Messages != 4 {
		t.Fatalf("the evicted Session has %d messages, want 4", got.Messages)
	}
}

// Eviction cancels an idle compaction in progress, as a message does: the
// compaction leaves nothing half-written, is not retried, and the new Run goes
// on once it has unwound.
func TestEvictionCancelsAnIdleCompactionInProgress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clock := newFakeClock()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	model := &askModel{started: make(chan struct{}), reply: recapModel()}
	runner, err := host.New(host.WithClock(host.Config{
		Store: testkit.AsStore(store), Instance: "a",
		Bounds: host.Bounds{MaxActiveSessions: 1},
		Profiles: registry(t, profile.AgentProfile{
			Name: "echo", Model: model,
			Compact: compaction.Compactor{Recap: compaction.ModelRecap{}},
		}), DefaultAgent: "echo", Warm: host.WarmPolicy{IdleMinTokens: -1},
	}, clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(ctx) })
	instance := instanceRecorder(t, runner)
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	runOn(t, runner, first.SessionID, "three")

	compacting := make(chan struct{})
	go func() {
		clock.Advance(55 * time.Minute)
		close(compacting)
	}()
	select {
	case <-model.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the idle compaction never asked for a Recap")
	}
	// A new Session needs the room the compacting one holds.
	runOn(t, runner, "", "other")
	select {
	case <-compacting:
	case <-time.After(10 * time.Second):
		t.Fatal("the idle compaction did not end")
	}
	// The Instance stream is delivered after the Run returns.
	testkit.Eventually(t, "an eviction", func() bool { return len(evictedIDs(t, instance)) >= 1 })
	if got := evictedIDs(t, instance); !slices.Equal(got, []string{first.SessionID}) {
		t.Fatalf("evicted %v, want [%s]", got, first.SessionID)
	}
	kinds := storedKinds(t, testkit.AsStore(store), first.SessionID)
	if count(kinds, core.EventKindCompactionStarted) != 1 || count(kinds, core.EventKindCompactionFailed) != 1 || count(kinds, core.EventKindSegmentClosed) != 0 {
		t.Fatalf("stored Events %v, want one canceled compaction and no Segment", kinds)
	}
	if runner.WarmSessions() != 1 || clock.Pending() != 2 {
		t.Fatalf("warm %d, timers %d, want only the new Session's", runner.WarmSessions(), clock.Pending())
	}
	// The evicted Session is intact in the store.
	if got := runOn(t, runner, first.SessionID, "four"); got.Messages != 8 {
		t.Fatalf("the evicted Session has %d messages, want 8", got.Messages)
	}
}
