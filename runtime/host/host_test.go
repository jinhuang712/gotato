package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

type callerKey struct{}

// refusingStore refuses the reads of the caller "mallory", as a store wrapper
// that authorizes by the request's context does, and pauses the first Load of
// anyone else.
type refusingStore struct {
	testkit.StoreParts

	entered, proceed chan struct{}
	block            atomic.Bool
}

func (s *refusingStore) refused(ctx context.Context) bool { return ctx.Value(callerKey{}) == "mallory" }

func (s *refusingStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if s.refused(ctx) {
		return record.Loaded{}, record.ErrNotFound
	}
	if s.block.CompareAndSwap(true, false) {
		close(s.entered)
		select {
		case <-s.proceed:
		case <-ctx.Done():
			return record.Loaded{}, ctx.Err()
		}
	}
	return s.StoreParts.Load(ctx, id)
}

func (s *refusingStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if s.refused(ctx) {
		return nil, record.ErrNotFound
	}
	return s.StoreParts.Log(ctx, id, after, limit)
}

// AbortSession asks the store whatever stage the Run is in: a caller the store
// refuses cannot stop a Run that is still loading its Record, as it cannot
// stop one that has a live Session.
func TestAbortSessionAuthorizesWhileTheRunIsLoading(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &refusingStore{StoreParts: testkit.PartsOf(testkit.MemStore()), entered: make(chan struct{}), proceed: make(chan struct{})}
	r := runnerOf(t, host.Config{Store: testkit.AsStore(store), Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	rec, err := r.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	store.block.Store(true)
	done := make(chan error, 1)
	go func() {
		_, runErr := r.Run(ctx, host.RunRequest{SessionID: rec.ID, Prompt: "owner request"})
		done <- runErr
	}()
	<-store.entered
	abortErr := r.AbortSession(context.WithValue(ctx, callerKey{}, "mallory"), rec.ID)
	close(store.proceed)
	if runErr := <-done; runErr != nil {
		t.Fatalf("the owner's Run was stopped by a refused caller: %v", runErr)
	}
	if !errors.Is(abortErr, record.ErrNotFound) {
		t.Fatalf("AbortSession by a refused caller = %v, want not_found", abortErr)
	}
}

// resolvingSet is a ToolSet that blocks while it resolves, as one that dials a
// remote server does, and hands the context it was given to the test.
type resolvingSet struct {
	entered chan context.Context
	release chan struct{}
}

func (resolvingSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "resolving"} }

func (s resolvingSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s.entered <- ctx
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.release:
		return nil, nil
	}
}

// resolvingRun is a Run that waits for its ToolSet.
type resolvingRun struct {
	runner *host.Runner
	id     string
	// resolving is the context the ToolSet resolves under.
	resolving context.Context
	done      chan error
	set       resolvingSet
}

// startResolving starts a Run whose ToolSet blocks and returns once the
// ToolSet is resolving.
func startResolving(t *testing.T) resolvingRun {
	t.Helper()
	set := resolvingSet{entered: make(chan context.Context, 1), release: make(chan struct{})}
	agent := profile.AgentProfile{Name: "slow", Model: testkit.EchoModel{}, ToolSets: []profile.ToolSet{{Set: set}}}
	r := runnerOf(t, host.Config{Store: testkit.MemStore(), Profiles: registry(t, agent), DefaultAgent: agent.Name})
	rec, err := r.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, e := r.Run(context.Background(), host.RunRequest{SessionID: rec.ID, Prompt: "start"})
		done <- e
	}()
	return resolvingRun{runner: r, id: rec.ID, resolving: <-set.entered, done: done, set: set}
}

// TestStreamRunAdmittedDoesNotWaitForSlowToolSet: the caller is told of the Run
// while a ToolSet is still asked, and the prompt is stored by then.
func TestStreamRunAdmittedDoesNotWaitForSlowToolSet(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	set := resolvingSet{entered: make(chan context.Context, 1), release: make(chan struct{})}
	agent := profile.AgentProfile{Name: "slow", Model: testkit.EchoModel{}, ToolSets: []profile.ToolSet{{Set: set}}}
	// The bound on a ToolSet is far off, so that it does not end what is blocked.
	r := runnerOf(t, host.Config{Store: testkit.MemStore(), Profiles: registry(t, agent), DefaultAgent: agent.Name, ToolSetTimeout: time.Hour})
	rec, err := r.CreateSession(ctx, host.CreateSessionRequest{Agent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	admitted, started := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		out, err := r.StreamRunAdmitted(ctx, host.RunRequest{SessionID: rec.ID, Prompt: "start"}, func() {
			close(admitted)
		}, func(event core.Event) error {
			if event.Kind() == core.EventKindRunStarted {
				close(started)
			}
			return nil
		})
		if err == nil && out.Result.Status != core.RunStatusCompleted {
			err = fmt.Errorf("Run status = %s, want completed", out.Result.Status)
		}
		done <- err
	}()
	testkit.Receive(t, "the ToolSet to start resolving", set.entered)
	testkit.Receive(t, "admitted to fire while Tools is blocked", admitted)
	testkit.Receive(t, "RunStarted to arrive while Tools is blocked", started)
	stored, err := r.Events(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(stored, func(event core.Event) bool { return event.Kind() == core.EventKindMessageCommitted }) {
		t.Fatalf("the caller was told of a Run whose prompt is not among the %d stored Events", len(stored))
	}
	close(set.release)
	if err := testkit.Receive(t, "the Run to finish after releasing Tools", done); err != nil {
		t.Fatal(err)
	}
}

// TestAbortCancelsToolSetResolution: an Abort reaches the ToolSet that is resolving.
func TestAbortCancelsToolSetResolution(t *testing.T) {
	t.Parallel()
	run := startResolving(t)
	if err := run.runner.AbortSession(context.Background(), run.id); err != nil {
		t.Fatal(err)
	}
	canceled := run.resolving.Err()
	close(run.set.release)
	if err := <-run.done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("the aborted Run ended with %v, want canceled", err)
	}
	if canceled == nil {
		t.Fatal("Abort returned while the ToolSet's context was still live")
	}
}

// TestDrainCancelsToolSetResolution: a Drain whose grace ends stops the ToolSet that is resolving.
func TestDrainCancelsToolSetResolution(t *testing.T) {
	t.Parallel()
	run := startResolving(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_ = run.runner.Drain(ctx)
	canceled := run.resolving.Err()
	close(run.set.release)
	if err := <-run.done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("the drained Run ended with %v, want canceled", err)
	}
	if canceled == nil {
		t.Fatal("Drain ended while the ToolSet's context was still live")
	}
}

// peekingModel calls a tool on its first call, and on its second reads the
// store to see what the Run has written so far.
type peekingModel struct {
	store store.Store
	mu    sync.Mutex
	id    string
	calls int
	seen  []models.Message
}

func (m *peekingModel) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	m.calls++
	call, id := m.calls, m.id
	m.mu.Unlock()
	if call == 1 {
		return testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: "lookup", Arguments: []byte(`{}`)})).Stream(ctx, models.ModelRequest{})
	}
	stored, err := store.Open(ctx, m.store.Records, id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.seen = stored.Messages()
	m.mu.Unlock()
	return testkit.NewFakeModel(testkit.Text("done")).Stream(ctx, models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m *peekingModel) Config() models.ModelConfig { return models.ModelConfig{} }

func TestEveryStepIsStoredBeforeTheNext(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	model := &peekingModel{store: store}
	runner, err := host.New(host.Config{Store: store, Profiles: registry(t, profile.AgentProfile{
		Name: "lookup", Model: model, Tools: []models.Tool{testkit.NewFakeTool("lookup", "found")},
	}), DefaultAgent: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	model.id = s.ID
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "find it"}); err != nil {
		t.Fatal(err)
	}
	// Before the second model call, the store held the prompt, the reply
	// that called the tool, and the tool's result.
	if len(model.seen) != 3 || model.seen[2].ToolResult == nil || model.seen[2].ToolResult.CallID != "call-1" || models.TextOf(model.seen[2]) != "found" {
		t.Fatalf("the store held %+v before the second model call", model.seen)
	}
}

// crashingStore fails every write, and every renewal of the instance's
// Liveness row, once a write has held a tool_started Entry, as the
// instance's death right after a tool starts would.
type crashingStore struct {
	testkit.StoreParts

	mu      sync.Mutex
	crashed bool
}

func (s *crashingStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.mu.Lock()
	crashed := s.crashed
	s.mu.Unlock()
	if crashed {
		return context.Canceled
	}
	return s.StoreParts.Beat(ctx, row, ttl)
}

func (s *crashingStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	s.mu.Lock()
	crashed := s.crashed
	for _, entry := range entries {
		if entry.Kind == core.EventKindToolStarted {
			s.crashed = true
		}
	}
	s.mu.Unlock()
	if crashed {
		return context.Canceled
	}
	return s.StoreParts.Append(ctx, id, after, entries, summary)
}

func TestACrashDuringAToolIsAnsweredOnTheNextRun(t *testing.T) {
	t.Parallel()
	backing := testkit.MemStore()
	agent := func(model models.Model) profile.AgentProfile {
		return profile.AgentProfile{Name: "lookup", Model: model, Tools: []models.Tool{testkit.NewFakeTool("lookup", "found")}}
	}
	// A short TTL lets the crashed instance's row expire quickly. The instance
	// that takes over is alive, so its TTL is long.
	crashLiveness := host.Heartbeat{TTL: 100 * time.Millisecond, Wait: 2 * time.Second}
	crashAgent := agent(testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: "lookup", Arguments: []byte(`{}`)})))
	crashing, err := host.New(host.Config{
		Store: testkit.AsStore(&crashingStore{StoreParts: testkit.PartsOf(backing)}), Heartbeat: crashLiveness,
		Profiles: registry(t, crashAgent), DefaultAgent: crashAgent.Name,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := crashing.CreateSession(ctx, host.CreateSessionRequest{Agent: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := crashing.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "find it"}); err == nil {
		t.Fatal("the Run succeeded on a store that stopped writing")
	}

	// Another instance takes the Session over.
	model := testkit.NewFakeModel(testkit.Text("sorry, let me retry"))
	next, err := host.New(host.Config{Store: backing, Heartbeat: host.Heartbeat{TTL: steadyLiveness.TTL, Wait: 2 * time.Second}, Profiles: registry(t, agent(model)), DefaultAgent: agent(model).Name})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "did it work?"}); err != nil {
		t.Fatal(err)
	}
	request, _ := model.LastRequest()
	var answer *models.ToolResult
	for _, message := range request.Messages {
		if message.ToolResult != nil && message.ToolResult.CallID == "call-1" {
			answer = message.ToolResult
		}
	}
	if answer == nil || answer.SafeError != record.StoppedToolResult {
		t.Fatalf("the next request answered call-1 with %+v, want the stopped answer", answer)
	}
	view, err := next.Record(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := view.Runs
	if len(runs) != 2 || runs[0].Error != "interrupted" || runs[1].Status != core.RunStatusCompleted {
		t.Fatalf("runs = %+v, want the crashed Run ended as interrupted", runs)
	}
}

// A compacted Session that goes on and is loaded by another instance builds
// the same Context as before the reload (ROADMAP Phase 4).
func TestCompactAppendReloadKeepsTheContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	first, err := host.New(host.Config{Store: store, Instance: "instance-a", Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := first.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"one", "two", "three"} {
		if _, err := first.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt}); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := first.Compact(ctx, s.ID, compaction.CompactConfig{KeepMessages: 2}); err != nil || !result.Replaced {
		t.Fatalf("Compact = %+v, %v", result, err)
	}
	if _, err := first.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "four"}); err != nil {
		t.Fatal(err)
	}
	before, err := first.Inspect(ctx, s.ID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	_ = first.Close(ctx)

	second, err := host.New(host.Config{Store: store, Instance: "instance-b", Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := second.Inspect(ctx, s.ID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if after.PrefixHash != before.PrefixHash || after.SelectedMessages != before.SelectedMessages {
		t.Fatalf("after the reload: prefix %s with %d messages, before %s with %d", after.PrefixHash, after.SelectedMessages, before.PrefixHash, before.SelectedMessages)
	}
	if before.SelectedMessages != 8 {
		t.Fatalf("the compacted Session holds %d messages, want the Segment's four, the kept two, and the last Run's two", before.SelectedMessages)
	}
}
