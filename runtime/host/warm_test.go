package host_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// warmAgent is the model of a warmInstance's Agent and its WarmPolicy.
type warmAgent struct {
	model models.Model
	warm  host.WarmPolicy
}

// warmInstance is an Instance over store with the warm Session's clock. Its
// Agent compacts an idle Session of any size, so a few short Runs are enough.
func warmInstance(t *testing.T, st store.Store, name string, clock host.Clock, agent warmAgent) *host.Runner {
	t.Helper()
	model, warm := agent.model, agent.warm
	if warm.IdleMinTokens == 0 {
		warm.IdleMinTokens = -1
	}
	runner, err := host.New(host.WithClock(host.Config{
		Store: st, Instance: name,
		Heartbeat: host.Heartbeat{TTL: 24 * time.Hour},
		Bounds:    host.Bounds{Queue: host.QueuePolicyWait},
		Profiles:  registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo", Warm: warm,
	}, clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

var storeKinds = []string{"memory", "file"}

// After a Run the Session stays in memory. The next Run finds the store's head
// where the copy left it, and runs on the copy: nothing is loaded, and no
// session_loaded is sent.
func TestWarmSessionIsReusedWhenTheHeadIsUnchanged(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			st := &tallyStore{StoreParts: testkit.PartsOf(sharedStores(t, kind)())}
			runner := warmInstance(t, testkit.AsStore(st), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
			instance := instanceRecorder(t, runner)

			first := runOn(t, runner, "", "one")
			if runner.WarmSessions() != 1 {
				t.Fatalf("warm Sessions = %d after a Run, want 1", runner.WarmSessions())
			}
			second := runOn(t, runner, first.SessionID, "two")
			third := runOn(t, runner, first.SessionID, "three")

			if loads := st.Loads(); loads != 0 {
				t.Fatalf("the store loaded the Session %d times, want 0: the copy was warm", loads)
			}
			if second.FinalText != "echo: two" || third.Messages != 6 {
				t.Fatalf("the Runs on the copy = %q with %d messages", second.FinalText, third.Messages)
			}
			for _, event := range instance.Events() {
				if _, loaded := event.(host.SessionLoaded); loaded {
					t.Fatal("a Run on a warm copy sent session_loaded")
				}
			}
			// The copy is the stored Session: a reader that loads it sees the same.
			view, err := store.Open(context.Background(), st.Records, first.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(view.Messages()); got != 6 {
				t.Fatalf("stored messages = %d, want 6", got)
			}
			// Each Run claimed the Session again, with the Epoch it held.
			claims := claimsOf(t, runner, first.SessionID)
			if len(claims) != 3 || claims[2].Epoch != claims[0].Epoch {
				t.Fatalf("claims = %+v, want three with one Epoch", claims)
			}
		})
	}
}

// session_saved counts the writes of its own Run. A warm copy writes for many
// Runs, and each Run's save is not the sum of the ones before.
func TestWarmRunsReportOnlyTheirOwnWrites(t *testing.T) {
	t.Parallel()
	runner := warmInstance(t, testkit.MemStore(), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	instance := instanceRecorder(t, runner)
	first := runOn(t, runner, "", "one")
	for _, prompt := range []string{"two", "three", "four"} {
		runOn(t, runner, first.SessionID, prompt)
	}
	testkit.Eventually(t, "five saves on the Instance's stream", func() bool {
		saved := 0
		for _, event := range instance.Events() {
			if _, ok := event.(host.SessionSaved); ok {
				saved++
			}
		}
		return saved >= 5 // the Session's creation saves too
	})
	var writes []int
	for _, event := range instance.Events() {
		if saved, ok := event.(host.SessionSaved); ok {
			writes = append(writes, saved.Writes)
		}
	}
	if last := writes[len(writes)-3:]; last[0] != last[1] || last[1] != last[2] {
		t.Fatalf("writes per Run = %v, want the warm Runs to report the same count", writes)
	}
}

// A warm copy and a Session loaded for the same Run hold the same Messages, so
// every Instance builds the same request.
func TestWarmCopyHoldsWhatALoadWouldBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		return testkit.Text(fmt.Sprintf("seen %d", len(request.Messages))), nil
	})
	runner := warmInstance(t, store, "a", newFakeClock(), warmAgent{model, host.WarmPolicy{}})
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	warm, err := runner.Inspect(ctx, first.SessionID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	cold := warmInstance(t, store, "b", newFakeClock(), warmAgent{model, host.WarmPolicy{}})
	loaded, err := cold.Inspect(ctx, first.SessionID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if warm.PrefixHash != loaded.PrefixHash {
		t.Fatalf("the warm copy builds %s, a load builds %s", warm.PrefixHash, loaded.PrefixHash)
	}
	// The model saw 1, then 3 messages: the copy carried the first Run.
	if got := runOn(t, runner, first.SessionID, "three").FinalText; got != "seen 5" {
		t.Fatalf("third reply = %q, want %q", got, "seen 5")
	}
}

// Another Instance writes the Record while the first holds a warm copy. The
// first Instance's next Run finds the head changed, drops the copy, loads the
// Session and runs on the new Record.
func TestStaleWarmCopyIsReloaded(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			open := sharedStores(t, kind)
			aStore := &tallyStore{StoreParts: testkit.PartsOf(open())}
			model := testkit.NewFuncModel(func(_ context.Context, _ models.ModelRequest) (testkit.Script, error) {
				return testkit.Text("ok"), nil
			})
			a := warmInstance(t, testkit.AsStore(aStore), "a", newFakeClock(), warmAgent{model, host.WarmPolicy{}})
			b := warmInstance(t, open(), "b", newFakeClock(), warmAgent{model, host.WarmPolicy{}})
			instance := instanceRecorder(t, a)

			first := runOn(t, a, "", "from-a-1")
			runOn(t, a, first.SessionID, "from-a-2")
			if aStore.Loads() != 0 {
				t.Fatalf("A loaded the Session: %d", aStore.Loads())
			}
			// B takes the idle Session over: A's copy holds no Claim.
			runOn(t, b, first.SessionID, "from-b")
			if got := b.WarmSessions(); got != 1 {
				t.Fatalf("B keeps %d warm Sessions, want 1", got)
			}

			again := runOn(t, a, first.SessionID, "from-a-3")
			if conflicts := aStore.Conflicts(); conflicts != 0 {
				t.Fatalf("A made %d writes that the store refused: the head check should have found the copy stale first", conflicts)
			}
			if loads := aStore.Loads(); loads != 1 {
				t.Fatalf("A loaded the Session %d times at its next Run, want 1", loads)
			}
			if again.Messages != 8 {
				t.Fatalf("A's Run ended with %d messages, want 8: the Run did not use B's", again.Messages)
			}
			var sawB bool
			for _, request := range model.Requests() {
				for _, message := range request.Messages {
					sawB = sawB || strings.Contains(models.TextOf(message), "from-b")
				}
			}
			if !sawB {
				t.Fatal("A's last request did not hold B's message")
			}
			if got := awaitUnloads(t, instance, 1); !slices.Equal(got, []string{"taken_over"}) {
				t.Fatalf("A's session_unloaded = %v, want [taken_over]", got)
			}
			if a.WarmSessions() != 1 {
				t.Fatalf("A keeps %d warm Sessions after the Run, want 1", a.WarmSessions())
			}
			view, err := store.Open(context.Background(), open().Records, first.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(view.Messages()); got != 8 {
				t.Fatalf("stored messages = %d, want 8", got)
			}
		})
	}
}

// A copy of a Session that was deleted and created again elsewhere is of
// another Record: the Run drops it and loads the new one, whatever the new
// Record's length.
func TestWarmCopyOfARecreatedSessionIsDropped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	a := warmInstance(t, st, "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	b := warmInstance(t, st, "b", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	first := runOn(t, a, "", "old")
	if err := b.DeleteSession(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: first.SessionID}); err != nil {
		t.Fatal(err)
	}
	again := runOn(t, a, first.SessionID, "new")
	if again.Messages != 2 {
		t.Fatalf("the Run ended with %d messages, want 2: it ran on the old Record", again.Messages)
	}
	view, err := store.Open(ctx, st.Records, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := models.TextOf(view.Messages()[0]); got != "new" {
		t.Fatalf("first stored message = %q, want the new Record's", got)
	}
}

// The TTL is per Agent, starts when a Run ends, and starts again with the next
// one. The Session then leaves memory and the next Run loads it.
func TestWarmSessionLeavesMemoryAtItsTTL(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			clock := newFakeClock()
			store := &tallyStore{StoreParts: testkit.PartsOf(sharedStores(t, kind)())}
			runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
			instance := instanceRecorder(t, runner)

			first := runOn(t, runner, "", "one")
			clock.Advance(59 * time.Minute)
			if runner.WarmSessions() != 1 {
				t.Fatal("the Session left memory before its TTL")
			}
			// A Run starts the TTL again.
			runOn(t, runner, first.SessionID, "two")
			clock.Advance(59 * time.Minute)
			if runner.WarmSessions() != 1 {
				t.Fatal("the TTL did not start again with the Run")
			}
			clock.Advance(time.Minute)
			if runner.WarmSessions() != 0 {
				t.Fatal("the Session is still in memory after its TTL")
			}
			if got := awaitUnloads(t, instance, 1); !slices.Equal(got, []string{"ttl"}) {
				t.Fatalf("session_unloaded = %v, want [ttl]", got)
			}
			if clock.Pending() != 0 {
				t.Fatalf("%d timers are left after the Session left", clock.Pending())
			}
			runOn(t, runner, first.SessionID, "three")
			if store.Loads() != 1 {
				t.Fatalf("loads = %d, want the one the Run after the TTL made", store.Loads())
			}
		})
	}
}

// The compact endpoint works on the warm copy, and leaves it warm.
func TestCompactUsesTheWarmCopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(store), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	result, err := runner.Compact(ctx, first.SessionID, compaction.CompactConfig{})
	if err != nil || !result.Replaced {
		t.Fatalf("Compact = %+v, %v", result, err)
	}
	if store.Loads() != 0 || runner.WarmSessions() != 1 {
		t.Fatalf("loads = %d, warm = %d, want 0 and 1", store.Loads(), runner.WarmSessions())
	}
	runOn(t, runner, first.SessionID, "three")
	if store.Loads() != 0 {
		t.Fatalf("the Run after the compaction loaded the Session %d times", store.Loads())
	}
}

// Deleting a Session drops its copy; draining and closing drop them all. An
// idle copy holds no Claim, so nothing is released or written.
func TestWarmCopiesAreDroppedOnDeleteDrainAndClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	clock := newFakeClock()
	runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
	instance := instanceRecorder(t, runner)
	a := runOn(t, runner, "", "a")
	b := runOn(t, runner, "", "b")
	c := runOn(t, runner, "", "c")
	if runner.WarmSessions() != 3 {
		t.Fatalf("warm Sessions = %d, want 3", runner.WarmSessions())
	}
	if err := runner.DeleteSession(ctx, a.SessionID); err != nil {
		t.Fatal(err)
	}
	if runner.WarmSessions() != 2 {
		t.Fatal("a deleted Session stayed warm")
	}
	writes := store.Appends()
	if err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if runner.WarmSessions() != 0 || store.Appends() != writes {
		t.Fatalf("after the drain: %d warm Sessions, %d writes", runner.WarmSessions(), store.Appends()-writes)
	}
	if clock.Pending() != 0 {
		t.Fatalf("%d timers are left", clock.Pending())
	}
	got := awaitUnloads(t, instance, 3)
	slices.Sort(got)
	if !slices.Equal(got, []string{"deleted", "drain", "drain"}) {
		t.Fatalf("session_unloaded = %v", got)
	}
	_, _ = b, c
}

func TestIdleScheduleOfAWarmPolicy(t *testing.T) {
	t.Parallel()
	// The schedule is observable through the compaction time: a TTL at or
	// below the lead does not compact right after a Run.
	clock := newFakeClock()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{TTL: 4 * time.Minute}})
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	runOn(t, runner, first.SessionID, "three")
	before := store.Appends()
	clock.Advance(time.Minute)
	if store.Appends() != before {
		t.Fatal("the Session was compacted before half its short TTL")
	}
	clock.Advance(time.Minute)
	if store.Appends() == before {
		t.Fatal("the Session was not compacted at half its short TTL")
	}
	clock.Advance(2 * time.Minute)
	if runner.WarmSessions() != 0 {
		t.Fatal("the Session did not leave at its TTL")
	}
}

// cancelOnLog cancels a context when the store is asked for the log tail once armed.
type cancelOnLog struct {
	testkit.StoreParts

	mu     sync.Mutex
	cancel context.CancelFunc
}

func (s *cancelOnLog) arm(cancel context.CancelFunc) {
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
}

func (s *cancelOnLog) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.StoreParts.Log(ctx, id, after, limit)
}

func TestCanceledRunKeepsTheWarmCopy(t *testing.T) {
	t.Parallel()
	store := &cancelOnLog{StoreParts: testkit.PartsOf(sharedStores(t, "memory")())}
	runner := warmInstance(t, testkit.AsStore(store), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	first := runOn(t, runner, "", "one")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store.arm(cancel)
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "two"}); err == nil {
		t.Fatal("a Run whose context was canceled succeeded")
	}
	if runner.WarmSessions() != 1 {
		t.Fatalf("warm Sessions = %d after a canceled Run, want 1", runner.WarmSessions())
	}
}
