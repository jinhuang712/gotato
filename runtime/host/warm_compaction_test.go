package host_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// retainingModel is a model whose provider keeps the prompt cache for a while.
type retainingModel struct {
	models.Model

	retention time.Duration
}

func (m retainingModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{CacheRetention: m.retention}}
}

// An idle Session is compacted by its own timer shortly before its prompt
// cache expires or it leaves memory, and leaves memory at its TTL. The
// compaction is the one a service's timer calls, and is recorded with the
// reason.
func TestIdleWarmSessionIsCompactedBeforeItLeaves(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		model     models.Model
		warm      host.WarmPolicy
		ttl       time.Duration
		compactAt time.Duration
		why       core.CompactionWhy
	}{
		{"cache unknown, before the TTL", testkit.EchoModel{}, host.WarmPolicy{}, time.Hour, 55 * time.Minute, core.CompactionWhyBeforeUnload},
		{"cache expires first", retainingModel{testkit.EchoModel{}, time.Hour}, host.WarmPolicy{TTL: 3 * time.Hour}, 3 * time.Hour, 55 * time.Minute, core.CompactionWhyBeforeCacheExpires},
		{"cache outlasts the TTL", retainingModel{testkit.EchoModel{}, 2 * time.Hour}, host.WarmPolicy{TTL: time.Hour}, time.Hour, 55 * time.Minute, core.CompactionWhyBeforeUnload},
		{"a retention of five minutes is not used", retainingModel{testkit.EchoModel{}, 5 * time.Minute}, host.WarmPolicy{}, time.Hour, 55 * time.Minute, core.CompactionWhyBeforeUnload},
		{"a cache of 30 minutes is the TTL", retainingModel{testkit.EchoModel{}, 30 * time.Minute}, host.WarmPolicy{}, 30 * time.Minute, 25 * time.Minute, core.CompactionWhyBeforeCacheExpires},
		{"a cache of two hours is the TTL", retainingModel{testkit.EchoModel{}, 2 * time.Hour}, host.WarmPolicy{}, 2 * time.Hour, 115 * time.Minute, core.CompactionWhyBeforeCacheExpires},
		{"a lead of its own", testkit.EchoModel{}, host.WarmPolicy{IdleLead: 10 * time.Minute}, time.Hour, 50 * time.Minute, core.CompactionWhyBeforeUnload},
	}
	for _, kind := range storeKinds {
		for _, c := range cases {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				clock := newFakeClock()
				store := &tallyStore{StoreParts: testkit.PartsOf(sharedStores(t, kind)())}
				runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{c.model, c.warm})
				instance := instanceRecorder(t, runner)
				first := runOn(t, runner, "", "one")
				runOn(t, runner, first.SessionID, "two")
				runOn(t, runner, first.SessionID, "three")
				before := storedKinds(t, testkit.AsStore(store), first.SessionID)

				clock.Advance(c.compactAt - time.Second)
				if got := storedKinds(t, testkit.AsStore(store), first.SessionID); len(got) != len(before) {
					t.Fatalf("the Session was written before its idle lead: %v", got[len(before):])
				}
				clock.Advance(time.Second)
				kinds := storedKinds(t, testkit.AsStore(store), first.SessionID)[len(before):]
				if count(kinds, core.EventKindCompactionEnded) != 1 || count(kinds, core.EventKindSegmentClosed) != 1 {
					t.Fatalf("after its idle lead the Session wrote %v, want one compaction with a Segment", kinds)
				}
				rec, err := runner.Record(context.Background(), first.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				var whys []core.CompactionWhy
				for _, event := range rec.Events {
					if started, ok := event.(core.CompactionStarted); ok {
						whys = append(whys, started.Why)
					}
				}
				if !slices.Equal(whys, []core.CompactionWhy{c.why}) {
					t.Fatalf("compaction reasons = %v, want [%s]", whys, c.why)
				}
				// The compaction released the Session: it is idle again.
				checkReleased(t, testkit.AsStore(store), first.SessionID, "a")
				if runner.WarmSessions() != 1 {
					t.Fatal("the compaction dropped the copy")
				}
				if len(unloads(instance)) != 0 {
					t.Fatalf("session_unloaded before the TTL: %v", unloads(instance))
				}

				clock.Advance(c.ttl - c.compactAt)
				if runner.WarmSessions() != 0 {
					t.Fatal("the Session is in memory after its TTL")
				}
				if got := awaitUnloads(t, instance, 1); !slices.Equal(got, []string{"ttl"}) {
					t.Fatalf("session_unloaded = %v, want [ttl]", got)
				}
				// The next Run loads the compacted Session and runs on its Segment.
				loadsBefore := store.Loads()
				result := runOn(t, runner, first.SessionID, "four")
				if store.Loads() != loadsBefore+1 {
					t.Fatalf("loads = %d, want one for the Run after the TTL", store.Loads()-loadsBefore)
				}
				if result.Messages <= 0 {
					t.Fatal("empty Run")
				}
			})
		}
	}
}

// The compaction the timer makes is the compaction a service's timer asks for:
// min_tokens skips a stretch too short to be worth a model call, and nothing is
// written for the skipped one.
func TestIdleCompactionSkipsAShortStretch(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{IdleMinTokens: 20000}})
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	runOn(t, runner, first.SessionID, "three")
	writes := store.Appends()
	clock.Advance(56 * time.Minute)
	if store.Appends() != writes {
		t.Fatalf("a stretch below the minimum was written: %d writes", store.Appends()-writes)
	}
	if runner.WarmSessions() != 1 {
		t.Fatal("the copy was dropped")
	}
	clock.Advance(4 * time.Minute)
	if runner.WarmSessions() != 0 {
		t.Fatal("the copy outlived its TTL")
	}
}

// A setting turns the idle compaction off; the Session still leaves at its TTL.
func TestIdleCompactionCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	runOn(t, runner, first.SessionID, "three")
	writes := store.Appends()
	clock.Advance(time.Hour)
	if store.Appends() != writes {
		t.Fatal("an idle Session was written with idle compaction off")
	}
	if kinds := storedKinds(t, testkit.AsStore(store), first.SessionID); count(kinds, core.EventKindCompactionStarted) != 0 {
		t.Fatalf("an idle compaction ran with the setting off: %v", kinds)
	}
	if runner.WarmSessions() != 0 {
		t.Fatal("the Session did not leave at its TTL")
	}
}

// idleCompaction is a warm Session of three Runs whose idle compaction is under
// way: it has asked for a Recap, which comes only once it is canceled.
type idleCompaction struct {
	runner *host.Runner
	clock  *fakeClock
	store  *tallyStore
	id     string
	ended  chan struct{}
}

func startIdleCompaction(t *testing.T, bounds host.Bounds) idleCompaction {
	t.Helper()
	c := idleCompaction{clock: newFakeClock(), store: &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}, ended: make(chan struct{})}
	model := &askModel{started: make(chan struct{}), reply: recapModel()}
	c.runner = runnerOf(t, host.WithClock(host.Config{
		Store: testkit.AsStore(c.store), Instance: "a", Bounds: bounds,
		Profiles: registry(t, profile.AgentProfile{
			Name: "echo", Model: model,
			Compact: compaction.Compactor{Recap: compaction.ModelRecap{}},
		}), DefaultAgent: "echo", Warm: host.WarmPolicy{IdleMinTokens: -1},
	}, c.clock))
	for _, prompt := range []string{"one", "two", "three"} {
		c.id = runOn(t, c.runner, c.id, prompt).SessionID
	}
	go func() {
		c.clock.Advance(55 * time.Minute)
		close(c.ended)
	}()
	testkit.Receive(t, "the idle compaction to ask for a Recap", model.started)
	return c
}

// isCanceled waits for the compaction to end, and checks that it left one
// canceled compaction in the Record and no Segment.
func (c idleCompaction) isCanceled(t *testing.T) {
	t.Helper()
	testkit.Receive(t, "the idle compaction to end", c.ended)
	kinds := storedKinds(t, testkit.AsStore(c.store), c.id)
	if count(kinds, core.EventKindCompactionStarted) != 1 || count(kinds, core.EventKindCompactionFailed) != 1 || count(kinds, core.EventKindSegmentClosed) != 0 {
		t.Fatalf("stored Events %v, want one canceled compaction and no Segment", kinds)
	}
}

// A message that arrives while the idle Session compacts cancels the
// compaction and is served first, though the policy rejects a Run on a busy
// Session. The compaction leaves nothing half-written.
func TestRunDuringAnIdleCompactionCancelsIt(t *testing.T) {
	t.Parallel()
	compacting := startIdleCompaction(t, host.Bounds{})
	// The queue policy is to reject a Run on a busy Session; this one is served.
	if result := runOn(t, compacting.runner, compacting.id, "four"); result.Messages != 8 {
		t.Fatalf("the Run ended with %d messages, want 8", result.Messages)
	}
	compacting.isCanceled(t)
	// The Run started the TTL again, and the compaction does not run twice.
	if compacting.runner.WarmSessions() != 1 {
		t.Fatal("the Run did not leave a warm copy")
	}
}

// A compaction that cannot be written stays local: nothing of it reaches the
// store, the copy is dropped, and the Session is usable on the next Run.
func TestFailedIdleCompactionIsDroppedAndTheSessionStaysUsable(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	store := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(store), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	instance := instanceRecorder(t, runner)
	first := runOn(t, runner, "", "one")
	runOn(t, runner, first.SessionID, "two")
	runOn(t, runner, first.SessionID, "three")

	store.mu.Lock()
	store.failCheckpoint = true
	store.mu.Unlock()
	clock.Advance(55 * time.Minute)

	if got := awaitUnloads(t, instance, 1); !slices.Equal(got, []string{"failed"}) {
		t.Fatalf("session_unloaded = %v, want [failed]", got)
	}
	if runner.WarmSessions() != 0 {
		t.Fatal("a copy that is ahead of the store stayed warm")
	}
	if kinds := storedKinds(t, testkit.AsStore(store), first.SessionID); count(kinds, core.EventKindCompactionEnded) != 0 {
		t.Fatalf("a failed compaction reached the store: %v", kinds)
	}
	result := runOn(t, runner, first.SessionID, "four")
	if result.Messages != 8 || store.Loads() != 1 {
		t.Fatalf("after the failure the Run ended with %d messages after %d loads, want 8 and 1", result.Messages, store.Loads())
	}
}

// Another Instance writes the Session during its idle time: the idle timer
// finds the head changed and drops the copy without a write.
func TestIdleCompactionDropsACopyAnotherInstanceReplaced(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	store := testkit.MemStore()
	a := warmInstance(t, store, "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	b := warmInstance(t, store, "b", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	instance := instanceRecorder(t, a)
	first := runOn(t, a, "", "one")
	runOn(t, a, first.SessionID, "two")
	runOn(t, b, first.SessionID, "three")
	before := storedKinds(t, store, first.SessionID)
	clock.Advance(55 * time.Minute)
	if got := storedKinds(t, store, first.SessionID); len(got) != len(before) {
		t.Fatalf("A wrote a Session that B holds: %v", got[len(before):])
	}
	if got := awaitUnloads(t, instance, 1); !slices.Equal(got, []string{"taken_over"}) || a.WarmSessions() != 0 {
		t.Fatalf("session_unloaded = %v with %d warm Sessions, want [taken_over] and 0", got, a.WarmSessions())
	}
}

// A store that fails the look at the head says nothing of the copy: the idle
// compaction is skipped, and the copy stays for the next Run.
func TestIdleCompactionKeepsACopyTheStoreSaidNothingOf(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	st := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(st), "a", clock, warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
	first := runOn(t, runner, "", "one")
	st.fail("Log", true)
	clock.Advance(55 * time.Minute)
	if runner.WarmSessions() != 1 {
		t.Fatal("the copy was dropped for one failed read")
	}
	st.fail("Log", false)
	runOn(t, runner, first.SessionID, "two")
}
