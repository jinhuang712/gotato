package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestRunDisposesOfTheLiveSession(t *testing.T) {
	t.Parallel()
	runner, st := newRunner(t)
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "hello", Metadata: map[string]string{"tenant": "a"}})
	if err != nil {
		t.Fatal(err)
	}
	if first.Result.Status != core.RunStatusCompleted || first.FinalText != "echo: hello" || first.Messages != 2 || first.Agent != "echo" {
		t.Fatalf("first = %+v", first)
	}
	// No agent survives the run; the session does.
	if runner.ActiveRuns() != 0 {
		t.Fatalf("active runs after completion = %d", runner.ActiveRuns())
	}
	s, err := store.View(ctx, st.Records, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if agent, _ := s.Get(metaAgentKey); agent != "echo" {
		t.Fatalf("session agent metadata = %q", agent)
	}
	if tenant, _ := s.Get("tenant"); tenant != "a" {
		t.Fatalf("request metadata not applied: %v", s.Metadata())
	}
	second, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Messages != 4 || second.Result.RunID == first.Result.RunID {
		t.Fatalf("second = %+v", second)
	}
	if runs := s.Runs(); len(runs) != 1 {
		t.Fatalf("stale handle should not see the second run: %d", len(runs))
	}
	fresh, _ := store.View(ctx, st.Records, first.SessionID)
	if len(fresh.Runs()) != 2 {
		t.Fatalf("store has %d runs, want 2", len(fresh.Runs()))
	}
}

// An Agent has the instruction and the ceiling its profile says, whatever the
// metadata of a Session holds under names like theirs.
func TestAnAgentOwnsItsInstructionAndAStoredSettingIsIgnored(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: testkit.DemoToolID, Arguments: []byte(`{"value":"v"}`)}),
		testkit.Text("done"),
	)
	runner, st := newRunner(t,
		profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}},
		profile.AgentProfile{Name: "tools", Model: model, Instruction: "spec instruction", Tools: []models.Tool{testkit.DemoEchoTool()}},
	)
	ctx := context.Background()
	id := plant(t, st, record.WithMetadata(map[string]string{
		metaAgentKey:       "tools",
		metaInstructionKey: "session instruction",
		metaCeilingKey:     "1",
	}))
	result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Result.Metrics.ToolCalls != 1 || result.Agent != "tools" {
		t.Fatalf("result = %+v", result)
	}
	request, _ := model.LastRequest()
	if instructionOf(request) != "spec instruction" || result.Compacted {
		t.Fatalf("instruction = %q, compacted = %v: a stored setting must not reach the Session", instructionOf(request), result.Compacted)
	}
	if len(request.Tools) != 3 || request.Tools[0].ID != testkit.DemoToolID || request.Tools[1].ID != "read_result" || request.Tools[2].ID != "read_segment" {
		t.Fatalf("tools = %+v", request.Tools)
	}
	stored, _ := store.View(ctx, st.Records, id)
	if len(stored.Messages()) != 4 {
		t.Fatalf("stored %d messages, want 4", len(stored.Messages()))
	}
	if _, err := runner.Run(ctx, host.RunRequest{Agent: "nope", Prompt: "x"}); !errors.Is(err, host.ErrUnknownAgent) {
		t.Fatalf("unknown agent err = %v", err)
	}
}

func TestStreamRunInspectCompactFork(t *testing.T) {
	t.Parallel()
	runner, st := newRunner(t)
	ctx := context.Background()
	var kinds []core.EventKind
	var classes []core.EventClass
	result, err := runner.StreamRun(ctx, host.RunRequest{Prompt: "hi"}, func(event core.Event) error {
		kinds = append(kinds, event.Kind())
		classes = append(classes, event.Class())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The Run's stream is the Session's own stored Events, ending at
	// run_ended; the store's timings are Instance Events and are not in it.
	// A new Session's stream opens with the Events that made it.
	last := len(kinds) - 1
	if kinds[0] != core.EventKindSessionCreated || !slices.Contains(kinds, core.EventKindRunStarted) || kinds[last] != core.EventKindRunEnded {
		t.Fatalf("kinds = %v", kinds)
	}
	for i, class := range classes {
		if class == core.EventClassInstance {
			t.Fatalf("the Run's stream carries %s: %v", kinds[i], kinds)
		}
	}
	for range 3 {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: result.SessionID, Prompt: "more"}); err != nil {
			t.Fatal(err)
		}
	}
	report, err := runner.Inspect(ctx, result.SessionID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if report.SelectedMessages != 8 || report.PrefixHash == "" {
		t.Fatalf("report = %+v", report)
	}
	compact, err := runner.Compact(ctx, result.SessionID, compaction.CompactConfig{KeepMessages: 2})
	if err != nil || !compact.Replaced || compact.MessagesAfter != 8 || compact.Compaction.Segment != 1 {
		t.Fatalf("compact = %+v err=%v", compact, err)
	}
	child, err := runner.Fork(ctx, host.ForkRequest{SessionID: result.SessionID})
	if err != nil || child.ParentID != result.SessionID {
		t.Fatalf("fork = %v err=%v", child, err)
	}
	if forked := viewOf(t, st, child.ID); forked.Len() != 8 || len(forked.Segments()) != 1 {
		t.Fatalf("the fork holds %d Messages and %d Segments, want 8 and 1", forked.Len(), len(forked.Segments()))
	}
	if _, err := store.View(ctx, st.Records, child.ID); err != nil {
		t.Fatal("fork not saved")
	}
	if _, err := runner.Inspect(ctx, "missing", host.InspectConfig{}); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("inspect missing err = %v", err)
	}
}

func TestAutoCompactFromSpecAndSession(t *testing.T) {
	t.Parallel()
	// The compaction between two Runs is off, so the Run itself compacts.
	inRun := func(cfg *host.Config) { cfg.Warm = host.WarmPolicy{NoIdleCompaction: true} }
	runner, st := newRunnerWith(t, inRun, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{CeilingTokens: 20000}}})
	ctx := context.Background()
	var last host.RunResponse
	for i := 0; i < 8 && !last.Compacted; i++ {
		var err error
		// A prompt past 1K tokens is folded in a Segment, so a compaction shrinks it.
		last, err = runner.Run(ctx, host.RunRequest{SessionID: last.SessionID, Prompt: strings.Repeat("word ", 4000)})
		if err != nil {
			t.Fatal(err)
		}
	}
	s, _ := store.View(ctx, st.Records, last.SessionID)
	if !last.Compacted {
		t.Fatalf("no Run compacted; the Session's compactions: %+v", s.Compactions())
	}
	if len(s.Compactions()) == 0 {
		t.Fatal("no compaction recorded")
	}
}

func TestCallerCancelReportsCanceled(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, st := newRunner(t, profile.AgentProfile{Name: "slow", Model: model})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{Prompt: "hi"})
		done <- result
	}()
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })
	cancel()
	result := <-done
	if result.Result.Status != core.RunStatusCanceled {
		t.Fatalf("caller cancel status = %q err=%v, want canceled", result.Result.Status, result.Result.Error)
	}
	stored, err := store.View(context.Background(), st.Records, result.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	runs := stored.Runs()
	if len(runs) != 1 || runs[0].Status != core.RunStatusCanceled {
		t.Fatalf("session run record = %+v, want canceled", runs)
	}
	close(block)
}

// countingStore wraps a Store and counts its loads.
type countingStore struct {
	testkit.StoreParts

	mu   sync.Mutex
	gets int
}

func (s *countingStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	s.mu.Lock()
	s.gets++
	s.mu.Unlock()
	return s.StoreParts.Load(ctx, id)
}

func TestRunLoadsTheSessionOnce(t *testing.T) {
	t.Parallel()
	store := &countingStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner, err := host.New(host.Config{Store: testkit.AsStore(store), Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	if store.gets != 1 {
		t.Fatalf("a Run loaded the Session %d times, want 1", store.gets)
	}
}

// A canceled Run settles inside its live Session, so its result must keep the
// RunID, Turns and metrics the Session reported. Before the fix, canceling
// the Prompt context made Prompt give up on the settled result, and every
// canceled Run came back with an empty RunID.
func TestCanceledRunKeepsItsRunID(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	defer close(block)
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, st := newRunner(t, profile.AgentProfile{Name: "slow", Model: model})
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan models.RunID, 1)
	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.StreamRun(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"}, func(event core.Event) error {
			if event.Kind() == core.EventKindRunStarted {
				started <- event.Head().RunID
			}
			return nil
		})
		done <- result
	}()
	runID := <-started
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })
	if err := runner.AbortSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.Result.Status != core.RunStatusCanceled || result.Result.RunID != runID || result.Result.Metrics.Turns != 1 {
		t.Fatalf("canceled result = %+v, want status canceled, RunID %s, one Turn", result.Result, runID)
	}
	saved, err := store.View(ctx, st.Records, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := saved.Runs()
	if len(runs) != 1 || runs[0].RunID != runID || runs[0].Status != core.RunStatusCanceled {
		t.Fatalf("stored Runs = %+v", runs)
	}
}

func TestRunUpdateSetsMetadataUnlessSkipSave(t *testing.T) {
	t.Parallel()
	runner, st := newRunner(t)
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hi", Update: map[string]string{"team": "orders"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hi", Update: map[string]string{"team": "billing"}, SkipSave: true}); err != nil {
		t.Fatal(err)
	}
	stored, err := store.View(ctx, st.Records, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if team, _ := stored.Get("team"); team != "orders" || stored.Len() != 2 {
		t.Fatalf("team = %q, messages = %d; want the saved Run's update and its two Messages", team, stored.Len())
	}
}

// A Run refused for its Agent writes nothing, the Update included.
func TestRunRefusedForItsAgentDoesNotApplyTheUpdate(t *testing.T) {
	t.Parallel()
	runner, st := newRunner(t)
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Agent: "nope", Prompt: "hi", Update: map[string]string{"team": "orders"}})
	if !errors.Is(err, host.ErrUnknownAgent) {
		t.Fatalf("err = %v, want ErrUnknownAgent", err)
	}
	stored, err := store.View(ctx, st.Records, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if team, ok := stored.Get("team"); ok {
		t.Fatalf("the stored Record has team = %q from a refused Run", team)
	}
}

// Continue takes no Prompt: a request with both is refused, not run with the
// Prompt dropped.
func TestRunContinueWithAPromptIsRefused(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t)
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hi", Continue: true})
	if !models.IsCode(err, models.CodeInvalidArgument) || !models.NotRun(err) {
		t.Fatalf("err = %v, want invalid_argument that did not run", err)
	}
}

// TestAPromptThatIsNotStoredIsRefused: a Run whose first write fails has no
// prompt in the Record, so its caller gets the error and is told of no Run.
func TestAPromptThatIsNotStoredIsRefused(t *testing.T) {
	t.Parallel()
	failing := testkit.NewFailingStore(core.EventKindRunStarted, errDiskFull)
	model := testkit.NewFakeModel(testkit.Text("ok"))
	runner := runnerOf(t, host.Config{
		Store:    testkit.AsStore(failing),
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
	})
	var told []string
	_, err := runner.StreamRunAdmitted(t.Context(), host.RunRequest{Prompt: "hi"},
		func() { told = append(told, "admitted") },
		func(event core.Event) error { told = append(told, string(event.Kind())); return nil })
	if !errors.Is(err, host.ErrNotPersisted) {
		t.Fatalf("err = %v, want ErrNotPersisted", err)
	}
	if len(told) != 0 || model.Calls() != 0 {
		t.Fatalf("the caller was told %v, and the model was called %d times, want neither", told, model.Calls())
	}
}

// StreamRunAdmitted calls admitted once the Run is admitted, whether or not
// there is a sink.
func TestStreamRunAdmittedCallsAdmittedWithANilSink(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t)
	calls := 0
	result, err := runner.StreamRunAdmitted(context.Background(), host.RunRequest{Prompt: "hi"}, func() { calls++ }, nil)
	if err != nil || result.FinalText != "echo: hi" {
		t.Fatalf("StreamRunAdmitted = %+v, %v", result, err)
	}
	if calls != 1 {
		t.Fatalf("admitted called %d times, want 1", calls)
	}
}

// A Runner keeps each Session in a Store, so any instance that shares the
// Store can run its next message.
func ExampleRunner_Run() {
	profiles := profile.NewRegistry(nil)
	if err := profiles.RegisterAgentProfileInline(profile.AgentProfile{Name: "default", Model: testkit.EchoModel{}}); err != nil {
		panic(err)
	}
	runner, err := host.New(host.Config{
		Store:        testkit.MemStore(), // store.NewFileStore(dir), or your own store.Store
		Profiles:     profiles,
		DefaultAgent: "default",
	})
	if err != nil {
		panic(err)
	}
	ctx := context.Background()
	defer func() { _ = runner.Close(ctx) }()

	first, err := runner.Run(ctx, host.RunRequest{Prompt: "hello"})
	if err != nil {
		panic(err)
	}
	// The same Session goes on, here or on another instance.
	second, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"})
	if err != nil {
		panic(err)
	}
	fmt.Println(first.FinalText)
	fmt.Println(second.FinalText)
	// Output:
	// echo: hello
	// echo: again
}
