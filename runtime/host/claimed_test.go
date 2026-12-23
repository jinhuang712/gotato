package host_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// settledEvents returns what the recorder saw up to now: it creates a Session
// on runner, whose Events come after all of it, and waits for them.
func settledEvents(t *testing.T, runner *host.Runner, rec *testkit.EventRecorder) []core.Event {
	t.Helper()
	marker, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	isMarker := func(event core.Event) bool { return string(event.Head().SessionID) == marker.ID }
	if !rec.Wait(testkit.HangLimit, isMarker) {
		t.Fatal("the Instance's stream never showed the last Session created")
	}
	return slices.DeleteFunc(slices.Clone(rec.Events()), isMarker)
}

// leaving returns the kinds and reasons of the Events that say how a Session
// left an Instance: a write that failed or was fenced, and a copy that went.
func leaving(events []core.Event) []string {
	var out []string
	for _, event := range events {
		switch e := event.(type) {
		case core.SessionUnloaded:
			out = append(out, "unloaded "+string(e.Why))
		case host.SessionFenced, host.StoreWriteFailed:
			out = append(out, string(event.Kind()))
		}
	}
	return out
}

// A Run whose Session another Instance took says so once, though its steps and
// its release are both refused.
func TestAFencedRunIsReportedOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	backing := testkit.MemStore()
	held := &gateModel{gate: make(chan struct{}), started: make(chan struct{})}
	a := instanceRunner(t, backing, "instance-a", held, steadyLiveness)
	b := instanceRunner(t, testkit.AsStore(deadHolders{StoreParts: testkit.PartsOf(backing), self: "instance-b"}), "instance-b", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	instance := instanceRecorder(t, a)
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "slow"})
		done <- err
	}()
	<-held.started
	runOn(t, b, s.ID, "taken")
	close(held.gate)
	if err := <-done; err == nil {
		t.Fatal("the fenced Run succeeded")
	}
	events := settledEvents(t, a, instance)
	if got := leaving(events); !slices.Equal(got, []string{"session_fenced"}) {
		t.Fatalf("Events = %v, want one session_fenced", got)
	}
	// It names the position that the refused write needed: the other's Claim has it.
	at := slices.IndexFunc(events, func(event core.Event) bool { return event.Kind() == host.EventKindSessionFenced })
	fenced, _ := events[at].(host.SessionFenced)
	stored, err := b.Events(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	taken := slices.IndexFunc(stored, func(event core.Event) bool {
		claim, ok := event.(core.SessionClaimed)
		return ok && isInstance(claim.Instance, "instance-b")
	})
	if want := stored[taken].Head().Number; fenced.Position != want {
		t.Fatalf("session_fenced at %d, want %d, where the other Instance claimed the Session", fenced.Position, want)
	}
}

// Whatever ends the use of a warm copy, the Instance's stream says once that it
// left memory, and why; and a failed write is told once.
func TestAWarmCopyLeavesMemoryWithOneReason(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	type world struct {
		a, b  *host.Runner
		store *faultStore
		id    string
	}
	for name, tc := range map[string]struct {
		use  func(t *testing.T, w world)
		want []string
	}{
		"deleted after another Instance ran it": {func(t *testing.T, w world) {
			t.Helper()
			runOn(t, w.b, w.id, "elsewhere")
			if err := w.a.DeleteSession(ctx, w.id); err != nil {
				t.Fatal(err)
			}
		}, []string{"unloaded taken_over"}},
		"deleted": {func(t *testing.T, w world) {
			t.Helper()
			if err := w.a.DeleteSession(ctx, w.id); err != nil {
				t.Fatal(err)
			}
		}, []string{"unloaded deleted"}},
		"a Run whose claim fails": {func(t *testing.T, w world) {
			t.Helper()
			w.store.fail("Append", true)
			if _, err := w.a.Run(ctx, host.RunRequest{SessionID: w.id, Prompt: "again"}); !models.IsCode(err, models.CodeStoreFailure) {
				t.Fatalf("Run = %v, want store_failure", err)
			}
		}, []string{"store_write_failed", "unloaded failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
			w := world{store: st}
			w.a = warmInstance(t, testkit.AsStore(st), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
			w.b = warmInstance(t, testkit.AsStore(st), "b", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
			w.id = runOn(t, w.a, "", "one").SessionID
			instance := instanceRecorder(t, w.a)
			tc.use(t, w)
			w.store.fail("Append", false)
			if got := leaving(settledEvents(t, w.a, instance)); !slices.Equal(got, tc.want) {
				t.Fatalf("Events = %v, want %v", got, tc.want)
			}
		})
	}
}

// A Run on a warm copy whose end cannot be written says that the write failed,
// and that the copy left memory: neither is told twice, or not at all.
func TestAFailedRunOnAWarmCopyIsToldOnce(t *testing.T) {
	t.Parallel()
	st := &failingSaveStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(st), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
	id := runOn(t, runner, "", "one").SessionID
	instance := instanceRecorder(t, runner)
	st.mu.Lock()
	st.failFinal = true
	st.mu.Unlock()
	if _, err := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "two"}); !errors.Is(err, host.ErrNotPersisted) {
		t.Fatalf("Run = %v, want ErrNotPersisted", err)
	}
	if got := leaving(settledEvents(t, runner, instance)); !slices.Equal(got, []string{"store_write_failed", "unloaded failed"}) {
		t.Fatalf("Events = %v, want one store_write_failed and one session_unloaded", got)
	}
}

// A Session whose delete fails is still there, and so is its warm copy.
func TestAFailedDeleteKeepsTheWarmCopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := warmInstance(t, testkit.AsStore(st), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{NoIdleCompaction: true}})
	id := runOn(t, runner, "", "one").SessionID
	st.fail("Delete", true)
	if err := runner.DeleteSession(ctx, id); !models.IsCode(err, models.CodeStoreFailure) {
		t.Fatalf("DeleteSession = %v, want store_failure", err)
	}
	if runner.WarmSessions() != 1 {
		t.Fatal("the copy of a Session that was not deleted left memory")
	}
}

// A Run on a warm copy that ends while the Instance drains is the last use of
// the copy, and its leaving is told as that of the idle copies is.
func TestAWarmCopyInUseLeavesMemoryWithTheDrain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := &holdOnce{inner: testkit.EchoModel{}, started: make(chan struct{}), gate: make(chan struct{})}
	runner := warmInstance(t, testkit.MemStore(), "a", newFakeClock(), warmAgent{model, host.WarmPolicy{NoIdleCompaction: true}})
	id := runOn(t, runner, "", "one").SessionID
	instance := instanceRecorder(t, runner)
	model.armed.Store(true)
	ran := runAside(runner, host.RunRequest{SessionID: id, Prompt: "two"})
	waitChan(t, "the Run to call the model", model.started)
	drained := make(chan error, 1)
	go func() { drained <- runner.Drain(ctx) }()
	testkit.Eventually(t, "the drain to begin", runner.Draining)
	close(model.gate)
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	if err := <-drained; err != nil {
		t.Fatal(err)
	}
	if got := leaving(settledEvents(t, runner, instance)); !slices.Equal(got, []string{"unloaded drain"}) {
		t.Fatalf("Events = %v, want one session_unloaded with why drain", got)
	}
}

// A change between two Runs goes to those who follow its Agent, also when a
// stream that does not name the Agent opened the Session's Feed first.
func TestAChangeBetweenRunsCarriesItsAgentsName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	ofAgent := instanceRecorder(t, runner, host.ForAgents("echo"))
	stream, err := runner.StreamSession(ctx, s.ID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	if err := runner.SetMetadata(ctx, s.ID, map[string]string{"color": "blue"}); err != nil {
		t.Fatal(err)
	}
	changed := func(event core.Event) bool { return event.Kind() == core.EventKindMetadataChanged }
	if !ofAgent.Wait(testkit.HangLimit, changed) {
		t.Fatalf("ForAgents saw %v, want the metadata_changed", ofAgent.Kinds())
	}
}

// The keys of one Update are written in their order, on every Run.
func TestTheKeysOfAnUpdateAreWrittenInOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	want := []string{"a", "b", "c", "d", "e", "f"}
	update := map[string]string{}
	for _, key := range want {
		update[key] = "set"
	}
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: created.ID, Prompt: "hi", Update: update}); err != nil {
		t.Fatal(err)
	}
	events, err := runner.Events(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range events {
		if changed, ok := event.(core.MetadataChanged); ok && update[changed.Key] != "" {
			got = append(got, changed.Key)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("metadata_changed = %v, want %v", got, want)
	}
}
