package host_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// pausable is a Session whose Runs call a Tool and then answer. Its model
// calls wait until release.
type pausable struct {
	*host.Runner

	id      string
	model   *testkit.FakeModel
	tool    *testkit.FakeTool
	release func()
}

func newPausable(t *testing.T, st store.Store, mutate ...func(*host.Config)) *pausable {
	t.Helper()
	gate := make(chan struct{})
	model := testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "act", Arguments: []byte(`{}`)}), testkit.Text("done"))
	model.Block = gate
	tool := testkit.NewFakeTool("act", "acted")
	mutate = append([]func(*host.Config){func(cfg *host.Config) {
		cfg.Instance, cfg.Address, cfg.Heartbeat = "instance-a", "http://instance-a.example:8080", steadyLiveness
	}}, mutate...)
	p := &pausable{model: model, tool: tool, release: sync.OnceFunc(func() { close(gate) })}
	p.Runner = newRunnerOn(t, st, profile.AgentProfile{Name: "a", Model: model, Tools: []models.Tool{tool}}, mutate...)
	t.Cleanup(p.release)
	s, err := p.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	p.id = s.ID
	return p
}

// run starts a Run on a goroutine of its own and gives its response, whatever
// its status.
func (p *pausable) run(ctx context.Context) chan host.RunResponse {
	done := make(chan host.RunResponse, 1)
	go func() {
		response, _ := p.Run(ctx, host.RunRequest{SessionID: p.id, Prompt: "go"})
		done <- response
	}()
	return done
}

// runUnsaved starts a Run that saves nothing, and returns once it calls the
// model.
func (p *pausable) runUnsaved(t *testing.T) chan host.RunResponse {
	t.Helper()
	done := make(chan host.RunResponse, 1)
	go func() {
		response, _ := p.Run(context.Background(), host.RunRequest{SessionID: p.id, Prompt: "go", SkipSave: true})
		done <- response
	}()
	testkit.Eventually(t, "a model call", func() bool { return p.model.Calls() == 1 })
	return done
}

// pauseBeforeTool starts a Run, pauses it under the key "user" during its model
// call, and returns once it waits before its Tool.
func (p *pausable) pauseBeforeTool(t *testing.T) (chan host.RunResponse, core.PauseState) {
	t.Helper()
	ctx := context.Background()
	done := p.run(ctx)
	testkit.Eventually(t, "a model call", func() bool { return p.model.Calls() == 1 })
	state, err := p.PauseSession(ctx, p.id, "", "user")
	if err != nil || state.RunID == "" || state.Waiting || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("PauseSession during the model call = %+v, %v; want requested and not waiting", state, err)
	}
	p.release()
	testkit.Eventually(t, "the paused Run to wait", func() bool { state, err = p.PauseState(ctx, p.id); return err != nil || state.Waiting })
	if err != nil || p.tool.Calls() != 0 {
		t.Fatalf("the paused Run = %+v, %v after %d Tool runs", state, err, p.tool.Calls())
	}
	return done, state
}

// A paused Run keeps its Session: messages queue in it, another Instance is
// told where it is, and once resumed it completes as the Run it was.
func TestAPausedRunKeepsItsSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	p := newPausable(t, st)
	done, state := p.pauseBeforeTool(t)

	sent, err := p.Send(ctx, host.MessageRequest{SessionID: p.id, Text: "steer"})
	if err != nil || !sent.Queued {
		t.Fatalf("Send to a paused Run = %+v, %v; want queued", sent, err)
	}
	other := messageRunner(t, st, "instance-b", "", testkit.EchoModel{})
	for name, call := range map[string]func() (core.PauseState, error){
		"pause":  func() (core.PauseState, error) { return other.PauseSession(ctx, p.id, "", "user") },
		"resume": func() (core.PauseState, error) { return other.ResumeSession(ctx, p.id, state.RunID, "user") },
		"state":  func() (core.PauseState, error) { return other.PauseState(ctx, p.id) },
	} {
		_, err := call()
		if !models.IsCode(err, host.CodeNotWriter) || !models.NotRun(err) {
			t.Errorf("%s on the other instance = %v, want not_writer", name, err)
		}
		if address, _ := host.WriterOf(err); address != "http://instance-a.example:8080" {
			t.Errorf("%s names the writer %q", name, address)
		}
	}
	if now, err := p.PauseState(ctx, p.id); err != nil || !now.Waiting || p.tool.Calls() != 0 {
		t.Fatalf("the Run went on: %+v, %v", now, err)
	}

	if after, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil || len(after.Keys) != 0 {
		t.Fatalf("ResumeSession = %+v, %v", after, err)
	}
	response := settled(t, done)
	if response.Result.Status != core.RunStatusCompleted || response.Result.RunID != state.RunID || p.tool.Calls() != 1 {
		t.Fatalf("the resumed Run = %+v after %d Tool runs", response.Result, p.tool.Calls())
	}
	want := []string{"user:go", "assistant:", "tool_result:acted", "user:steer", "assistant:done"}
	if got := transcriptOf(t, p.Runner, p.id); !equal(got, want) {
		t.Fatalf("transcript = %v, want %v", got, want)
	}
}

// A pause is not kept for a Run to come, and a late call for a Run that is
// over leaves the one that follows alone.
func TestAPauseIsForTheRunGoing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPausable(t, testkit.MemStore())
	noRun := func(when string, runID models.RunID) {
		t.Helper()
		_, pauseErr := p.PauseSession(ctx, p.id, runID, "user")
		_, resumeErr := p.ResumeSession(ctx, p.id, "run-over", "user")
		if !errors.Is(pauseErr, host.ErrNoRun) || !errors.Is(resumeErr, host.ErrNoRun) {
			t.Fatalf("%s: pause = %v, resume = %v; want ErrNoRun", when, pauseErr, resumeErr)
		}
	}
	noRun("idle", "")
	if _, err := p.PauseState(ctx, p.id); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("PauseState of an idle Session = %v, want ErrNoRun", err)
	}
	if _, err := p.PauseSession(ctx, "missing", "", "user"); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("PauseSession of a missing Session = %v, want not_found", err)
	}

	done, state := p.pauseBeforeTool(t)
	noRun("another Run", "run-over")
	if _, err := p.PauseSession(ctx, p.id, "", ""); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("PauseSession with no key = %v, want invalid_argument", err)
	}
	if now, err := p.PauseState(ctx, p.id); err != nil || !now.Waiting || now.RunID != state.RunID {
		t.Fatalf("the paused Run = %+v, %v", now, err)
	}
	if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	settled(t, done)
	noRun("after the Run", "")
	if response := settled(t, p.run(ctx)); response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the next Run = %+v, want completed and not paused", response.Result)
	}
}

// A caller the store refuses can neither pause a Run, nor resume it, nor see
// how it stands.
func TestARefusedCallerCannotPause(t *testing.T) {
	t.Parallel()
	p := newPausable(t, testkit.AsStore(guarded{testkit.PartsOf(testkit.MemStore())}))
	done, state := p.pauseBeforeTool(t)
	stranger := context.WithValue(context.Background(), stranger{}, true)
	_, pauseErr := p.PauseSession(stranger, p.id, "", "stranger")
	_, resumeErr := p.ResumeSession(stranger, p.id, state.RunID, "user")
	_, stateErr := p.PauseState(stranger, p.id)
	for _, err := range []error{pauseErr, resumeErr, stateErr} {
		if !models.IsCode(err, models.CodeNotFound) {
			t.Errorf("a refused caller got %v, want not_found", err)
		}
	}
	now, err := p.ResumeSession(context.Background(), p.id, state.RunID, "user")
	if err != nil || len(now.Keys) != 0 {
		t.Fatalf("after the refused calls ResumeSession = %+v, %v; want no key left", now, err)
	}
	settled(t, done)
}

// A message that is stuck in the store holds up no call for the pause of its
// Run.
func TestPauseCallsDoNotWaitBehindAStalledMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newKindGate(testkit.MemStore(), core.EventKindMessageQueued)
	queued := st.holds[core.EventKindMessageQueued]
	p := newPausable(t, testkit.AsStore(st))
	done, state := p.pauseBeforeTool(t)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, _ = p.Send(ctx, host.MessageRequest{SessionID: p.id, Text: "steer"})
	}()
	testkit.Receive(t, "the message to be stuck in the store", queued.entered)
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		if got, err := p.PauseSession(ctx, p.id, "", "parent"); err != nil || !slices.Equal(got.Keys, []string{"parent", "user"}) {
			t.Errorf("PauseSession = %+v, %v", got, err)
		}
		if got, err := p.PauseState(ctx, p.id); err != nil || !got.Waiting {
			t.Errorf("PauseState = %+v, %v", got, err)
		}
		if got, err := p.ResumeSession(ctx, p.id, state.RunID, "parent"); err != nil || !slices.Equal(got.Keys, []string{"user"}) {
			t.Errorf("ResumeSession = %+v, %v", got, err)
		}
	}()
	select {
	case <-answered:
	case <-time.After(testkit.HangLimit):
		t.Error("the pause calls wait behind the message")
	}
	close(queued.proceed)
	testkit.Receive(t, "the pause calls to answer", answered)
	testkit.Receive(t, "Send to return", sent)
	if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	settled(t, done)
}

// onRead calls what a caller put in its ctx as the store answers its read.
type onRead struct{ testkit.StoreParts }

type onReadKey struct{}

func (s onRead) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	entries, err := s.StoreParts.Log(ctx, id, after, limit)
	if call, ok := ctx.Value(onReadKey{}).(func()); ok {
		call()
	}
	return entries, err
}

// A call whose ctx has ended changes no pause: its caller is told that it failed.
func TestACallThatEndedChangesNoPause(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPausable(t, testkit.AsStore(onRead{testkit.PartsOf(testkit.MemStore())}))
	done, state := p.pauseBeforeTool(t)
	ending := func() context.Context {
		ended, cancel := context.WithCancel(ctx)
		return context.WithValue(ended, onReadKey{}, func() { cancel() })
	}
	if _, err := p.PauseSession(ending(), p.id, "", "late"); !errors.Is(err, context.Canceled) {
		t.Errorf("PauseSession = %v, want canceled", err)
	}
	if _, err := p.ResumeSession(ending(), p.id, state.RunID, "user"); !errors.Is(err, context.Canceled) {
		t.Errorf("ResumeSession = %v, want canceled", err)
	}
	if now, err := p.PauseState(ctx, p.id); err != nil || !now.Waiting || !slices.Equal(now.Keys, []string{"user"}) {
		t.Fatalf("the Run = %+v, %v; want paused as before", now, err)
	}
	if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	settled(t, done)
}
