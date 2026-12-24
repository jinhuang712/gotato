package host_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

type handoffRig struct {
	runner *host.Runner
	hold   *holdAtTheEnd
	id     string
	ended  *testkit.EventRecorder
	done   chan host.RunResponse
}

// startHeld starts a Run on a Runner with the default busy policy (reject),
// and returns when it has settled and is held.
func startHeld(t *testing.T) *handoffRig {
	t.Helper()
	return startHeldAgent(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
}

// startHeldAgent is startHeld for the Agent "echo" as given.
func startHeldAgent(t *testing.T, agent profile.AgentProfile, mutate ...func(*host.Config)) *handoffRig {
	t.Helper()
	cfg := host.Config{
		Store:    testkit.MemStore(),
		Profiles: registry(t, agent), DefaultAgent: agent.Name,
	}
	for _, m := range mutate {
		m(&cfg)
	}
	runner := runnerOf(t, cfg)
	rig := &handoffRig{runner: runner, hold: newHold(), done: make(chan host.RunResponse, 1)}
	runner.SetBeforeDetach(rig.hold.hook)
	s, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	rig.id = s.ID
	sub, err := runner.SubscribeInstance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rig.ended = testkit.RecordSubscription(sub)
	go func() {
		result, _ := runner.Run(context.Background(), host.RunRequest{SessionID: rig.id, Prompt: "hello"})
		rig.done <- result
	}()
	select {
	case <-rig.hold.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("the Run never settled")
	}
	return rig
}

// release lets the held Run go and returns its result.
func (r *handoffRig) release(t *testing.T) host.RunResponse {
	t.Helper()
	close(r.hold.proceed)
	select {
	case result := <-r.done:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("the held Run did not return")
		return host.RunResponse{}
	}
}

// waitFollowingRun waits until the held Run and the one that follows it have
// ended on the Instance.
func (r *handoffRig) waitFollowingRun(t *testing.T) {
	t.Helper()
	if !testkit.Within(testkit.HangLimit, func() bool { return len(r.ended.OfKind(core.EventKindRunEnded)) >= 2 }) {
		t.Fatalf("fewer than 2 Runs ended; got %v", r.ended.Kinds())
	}
}

func (r *handoffRig) send(t *testing.T, kind host.MessageKind, text string) models.MessageID {
	t.Helper()
	result, err := r.runner.Send(context.Background(), host.MessageRequest{SessionID: r.id, Kind: kind, Text: text})
	if err != nil || !result.Queued {
		t.Fatalf("Send(%s) = %+v, %v; want queued", text, result, err)
	}
	return models.MessageID(result.MessageID)
}

// handedOff is what the Record says of the Session's messages and Runs.
type handedOff struct {
	committed []models.MessageID
	// dropped gives why each dropped message was dropped.
	dropped map[models.MessageID]string
	runs    int
}

func (r *handoffRig) events(t *testing.T) (got handedOff) {
	t.Helper()
	events, err := r.runner.Events(context.Background(), r.id)
	if err != nil {
		t.Fatal(err)
	}
	got.dropped = map[models.MessageID]string{}
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageCommitted:
			got.committed = append(got.committed, e.Message.ID)
		case core.MessageDropped:
			got.dropped[e.MessageID] = string(e.Why)
		case core.RunStarted:
			got.runs++
		}
	}
	return got
}

// A message the Runner accepted as queued after the Run's last point of taking
// one runs in a Run that follows, on the same Session.
func TestAMessageAcceptedAtTheEndRunsInAFollowingRun(t *testing.T) {
	t.Parallel()
	rig := startHeld(t)
	id := rig.send(t, host.MessageKindSteer, "late")
	first := rig.release(t)
	if first.FinalText != "echo: hello" {
		t.Fatalf("the first Run answered %q; its own result is unchanged", first.FinalText)
	}
	rig.waitFollowingRun(t)

	if got := transcriptOf(t, rig.runner, rig.id); !equal(got, []string{"user:hello", "assistant:echo: hello", "user:late", "assistant:echo: late"}) {
		t.Fatalf("transcript = %v", got)
	}
	got := rig.events(t)
	if got.runs != 2 || len(got.dropped) != 0 {
		t.Fatalf("%d Runs, dropped %v; want 2 Runs and nothing dropped", got.runs, got.dropped)
	}
	if !slices.Contains(got.committed, id) {
		t.Fatalf("message %s the caller was told was queued was never committed (%v)", id, got.committed)
	}
}

// The first message of a following Run is committed with the source it was
// queued under, not as a prompt, and the prompt of the Run a caller started
// stays a prompt.
func TestAFollowingRunCommitsItsFirstMessageWithItsSource(t *testing.T) {
	t.Parallel()
	for _, kind := range []host.MessageKind{host.MessageKindSteer, host.MessageKindFollowUp} {
		t.Run(string(kind), func(t *testing.T) {
			rig := startHeld(t)
			id := rig.send(t, kind, "late")
			rig.release(t)
			rig.waitFollowingRun(t)
			events, err := rig.runner.Events(context.Background(), rig.id)
			if err != nil {
				t.Fatal(err)
			}
			sources := map[string]core.MessageSource{}
			for _, event := range events {
				if e, ok := event.(core.MessageCommitted); ok && e.Message.Role == models.RoleUser {
					sources[models.TextOf(e.Message)] = e.Source
					if e.Message.ID == id && e.Source != core.MessageSource(kind) {
						t.Fatalf("message %s was committed as %q, want %q", id, e.Source, kind)
					}
				}
			}
			if sources["hello"] != core.MessageSourcePrompt || sources["late"] != core.MessageSource(kind) {
				t.Fatalf("committed sources = %v, want hello:prompt and late:%s", sources, kind)
			}
		})
	}
}

// A caller finds what became of its request in the Record alone: a message that
// waits names the request that sent it, and a Run that follows names the
// request of the message it starts with.
func TestAWaitingMessageAndTheRunItStartsNameItsRequest(t *testing.T) {
	t.Parallel()
	rig := startHeld(t)
	for _, request := range []string{"req-1", "req-2"} {
		if sent, err := rig.runner.Send(t.Context(), host.MessageRequest{SessionID: rig.id, Text: request, RequestID: request}); err != nil || !sent.Queued {
			t.Fatalf("Send(%s) = %+v, %v; want queued", request, sent, err)
		}
	}
	rig.release(t)
	rig.waitFollowingRun(t)
	events, err := rig.runner.Events(t.Context(), rig.id)
	if err != nil {
		t.Fatal(err)
	}
	var queued, started []string
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageQueued:
			queued = append(queued, e.RequestID)
		case core.RunStarted:
			started = append(started, e.RequestID)
		}
	}
	if !equal(queued, []string{"req-1", "req-2"}) || !equal(started, []string{"", "req-1"}) {
		t.Fatalf("queued by %q and started by %q, want req-1 and req-2, and none and req-1", queued, started)
	}
}

// Several leftovers keep the order they were accepted in, a Steer and a
// FollowUp alike, and run in one Run.
func TestLeftoverMessagesKeepTheirOrder(t *testing.T) {
	t.Parallel()
	rig := startHeld(t)
	ids := []models.MessageID{
		rig.send(t, host.MessageKindSteer, "one"),
		rig.send(t, host.MessageKindFollowUp, "two"),
		rig.send(t, host.MessageKindSteer, "three"),
		rig.send(t, host.MessageKindFollowUp, "four"),
	}
	rig.release(t)
	rig.waitFollowingRun(t)

	want := []string{"user:hello", "assistant:echo: hello", "user:one", "assistant:echo: one", "user:two", "user:three", "user:four", "assistant:echo: four"}
	if got := transcriptOf(t, rig.runner, rig.id); !equal(got, want) {
		t.Fatalf("transcript = %v, want %v", got, want)
	}
	got := rig.events(t)
	if got.runs != 2 || len(got.dropped) != 0 {
		t.Fatalf("%d Runs, dropped %v", got.runs, got.dropped)
	}
	// The committed IDs after the first Run's prompt are the accepted IDs, in order.
	committed := got.committed
	if len(committed) != 5 || committed[1] != ids[0] || committed[2] != ids[1] || committed[3] != ids[2] || committed[4] != ids[3] {
		t.Fatalf("committed %v, want the accepted %v in order after the first prompt", committed, ids)
	}
}

// A drain does not start a Run for what is left: the message is dropped, and
// the Event says why.
func TestADrainDropsTheLeftoversWithTheReason(t *testing.T) {
	t.Parallel()
	rig := startHeld(t)
	id := rig.send(t, host.MessageKindSteer, "late")
	drained := make(chan error, 1)
	go func() { drained <- rig.runner.Drain(context.Background()) }()
	testkit.Eventually(t, "the drain to begin", rig.runner.Draining)
	rig.release(t)
	if err := <-drained; err != nil {
		t.Fatal(err)
	}

	got := rig.events(t)
	if got.runs != 1 || got.dropped[id] != "draining" {
		t.Fatalf("%d Runs, dropped %v; want 1 Run and the message dropped for draining", got.runs, got.dropped)
	}
	if got := transcriptOf(t, rig.runner, rig.id); !equal(got, []string{"user:hello", "assistant:echo: hello"}) {
		t.Fatalf("transcript = %v", got)
	}
}

// A Stop that reaches the Run ends the work the leftovers were meant for.
func TestAStopDropsTheLeftovers(t *testing.T) {
	t.Parallel()
	rig := startHeld(t)
	id := rig.send(t, host.MessageKindFollowUp, "late")
	if err := rig.runner.AbortSession(context.Background(), rig.id); err != nil {
		t.Fatal(err)
	}
	rig.release(t)

	got := rig.events(t)
	if got.runs != 1 || got.dropped[id] != "run_ended" {
		t.Fatalf("%d Runs, dropped %v; want 1 Run and the message dropped for run_ended", got.runs, got.dropped)
	}
}

// A message the live Session refuses while it is still attached (an Interrupt
// after the Run settled) makes Send wait for the Session to be withdrawn; it
// does not go round its loop again and again.
func TestSendDoesNotSpinOnALiveSessionThatRefuses(t *testing.T) {
	t.Parallel()
	rig := startHeld(t)
	var rounds atomic.Int64
	rig.runner.SetOnSendRetry(func() { rounds.Add(1) })
	sent := make(chan error, 1)
	go func() {
		_, err := rig.runner.Send(context.Background(), host.MessageRequest{SessionID: rig.id, Kind: host.MessageKindInterrupt, Text: "stop"})
		sent <- err
	}()
	time.Sleep(100 * time.Millisecond)
	if n := rounds.Load(); n > 2 {
		t.Fatalf("Send went round its loop %d times while the Run was held", n)
	}
	rig.release(t)
	select {
	case err := <-sent:
		if err != nil {
			t.Fatalf("Send = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Send did not return after the Run was released")
	}
}

// loadFails is a Store whose Load fails once armed.
type loadFails struct {
	testkit.StoreParts

	armed atomic.Bool
}

func (s *loadFails) Load(ctx context.Context, id string) (record.Loaded, error) {
	if s.armed.Load() {
		return record.Loaded{}, errors.New("store down")
	}
	return s.StoreParts.Load(ctx, id)
}

// A following Run that cannot open the Session drops each message it was to
// take, with run_failed, on the Instance's stream; nothing can be written to the
// Record. A Run that follows without failing drops nothing (the tests above).
func TestAFollowingRunThatFailsDropsItsMessages(t *testing.T) {
	t.Parallel()
	store := &loadFails{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := runnerOf(t, host.Config{
		Store:    testkit.AsStore(store),
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo", Warm: host.WarmPolicy{TTL: -1},
	})
	hold := newHold()
	runner.SetBeforeDetach(hold.hook)
	s, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := runner.SubscribeInstance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	recorded := testkit.RecordSubscription(sub)
	done := make(chan struct{})
	go func() {
		_, _ = runner.Run(context.Background(), host.RunRequest{SessionID: s.ID, Prompt: "hello"})
		close(done)
	}()
	<-hold.reached
	var ids []models.MessageID
	for _, text := range []string{"one", "two"} {
		result, err := runner.Send(context.Background(), host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindFollowUp, Text: text})
		if err != nil || !result.Queued {
			t.Fatalf("Send(%s) = %+v, %v; want queued", text, result, err)
		}
		ids = append(ids, models.MessageID(result.MessageID))
	}
	store.armed.Store(true)
	close(hold.proceed)
	<-done

	if !testkit.Within(testkit.HangLimit, func() bool { return len(recorded.OfKind(core.EventKindMessageDropped)) >= len(ids) }) {
		t.Fatalf("got %v; want a message_dropped for each of %v", recorded.Kinds(), ids)
	}
	for i, event := range recorded.OfKind(core.EventKindMessageDropped) {
		dropped, ok := event.(core.MessageDropped)
		if !ok {
			t.Fatalf("event = %T, want core.MessageDropped", event)
		}
		if dropped.MessageID != ids[i] || dropped.Why != "run_failed" {
			t.Fatalf("dropped %+v; want message %s with why run_failed", dropped, ids[i])
		}
	}
}

// vanishingDefinitions are Definitions whose rows can be dropped.
type vanishingDefinitions struct {
	store.Definitions

	gone atomic.Bool
}

func (d *vanishingDefinitions) vanish() { d.gone.Store(true) }

func (d *vanishingDefinitions) LoadDefinition(ctx context.Context, kind, name string) ([]byte, error) {
	if d.gone.Load() {
		return nil, record.ErrNotFound
	}
	return d.Definitions.LoadDefinition(ctx, kind, name)
}

// A following Run that opened the Session and then finds its Agent gone writes
// the drops in the Record, where the message_queued Events are, and they reach
// the Session's subscribers too.
func TestAFollowingRunWithoutItsAgentDropsInTheRecord(t *testing.T) {
	t.Parallel()
	defs := &vanishingDefinitions{Definitions: store.NewMemoryDefinitions()}
	if err := defs.SaveDefinition(context.Background(), profile.KindAgentProfile, "echo", []byte(`{"model":"echo"}`)); err != nil {
		t.Fatal(err)
	}
	rig := startHeldAgent(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}, func(cfg *host.Config) {
		catalog, err := profile.NewCatalog(map[string]models.Model{"echo": testkit.EchoModel{}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		reg := profile.NewRegistry(catalog)
		if err := reg.RegisterAgentProfileWithStore("echo", defs); err != nil {
			t.Fatal(err)
		}
		cfg.Profiles = reg
	})
	id := rig.send(t, host.MessageKindSteer, "late")
	defs.vanish() // as a deploy that drops the profile would
	rig.release(t)

	// The Record has the drop before the Instance's stream delivers it.
	dropped := testkit.Within(testkit.HangLimit, func() bool {
		return rig.events(t).dropped[id] == "run_failed" && len(rig.ended.OfKind(core.EventKindMessageDropped)) == 1
	})
	if !dropped {
		t.Fatalf("dropped %v, Instance stream has %d; want message %s dropped for run_failed in the Record and once on the stream",
			rig.events(t).dropped, len(rig.ended.OfKind(core.EventKindMessageDropped)), id)
	}
	if got := transcriptOf(t, rig.runner, rig.id); !equal(got, []string{"user:hello", "assistant:echo: hello"}) {
		t.Fatalf("transcript = %v", got)
	}
}

// A following Run whose first message cannot be committed (the Session is at
// its message limit) ends without taking it: the message is reported dropped,
// so its message_queued is closed in the Record.
func TestAFollowingRunThatCannotCommitItsFirstMessageDropsIt(t *testing.T) {
	t.Parallel()
	rig := startHeldAgent(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, Limits: &core.Limits{MaxMessages: 2}})
	id := rig.send(t, host.MessageKindSteer, "late")
	rig.release(t)
	rig.waitFollowingRun(t)

	// The following Run saves after it ends, so the Record is read until the
	// drop is in it.
	var open map[models.MessageID]int
	var why map[models.MessageID]string
	closed := testkit.Within(testkit.HangLimit, func() bool {
		events, err := rig.runner.Events(context.Background(), rig.id)
		if err != nil {
			t.Fatal(err)
		}
		// Every message_queued is closed once, by a commit or a drop.
		open = map[models.MessageID]int{}
		why = map[models.MessageID]string{}
		for _, event := range events {
			switch e := event.(type) {
			case core.MessageQueued:
				open[e.MessageID]++
			case core.MessageCommitted:
				if open[e.Message.ID] > 0 {
					open[e.Message.ID]--
				}
			case core.MessageDropped:
				open[e.MessageID]--
				why[e.MessageID] = string(e.Why)
			}
		}
		return open[id] == 0 && why[id] == "run_failed"
	})
	if !closed {
		t.Fatalf("message %s: open count %d, dropped for %q; want closed by a run_failed drop", id, open[id], why[id])
	}
}
