package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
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
	waitFor(t, func() bool { return p.model.Calls() == 1 })
	return done
}

// pauseBeforeTool starts a Run, pauses it under key during its model call, and
// returns once it waits before its Tool.
func (p *pausable) pauseBeforeTool(t *testing.T, key string) (chan host.RunResponse, core.PauseState) {
	t.Helper()
	ctx := context.Background()
	done := p.run(ctx)
	waitFor(t, func() bool { return p.model.Calls() == 1 })
	state, err := p.PauseSession(ctx, p.id, "", key)
	if err != nil || state.RunID == "" || state.Waiting || !slices.Equal(state.Keys, []string{key}) {
		t.Fatalf("PauseSession during the model call = %+v, %v; want requested and not waiting", state, err)
	}
	p.release()
	waitFor(t, func() bool { state, err = p.PauseState(ctx, p.id); return err != nil || state.Waiting })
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
	st := memStore()
	p := newPausable(t, st)
	done, state := p.pauseBeforeTool(t, "user")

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
	p := newPausable(t, memStore())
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

	done, state := p.pauseBeforeTool(t, "user")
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

// Every way to end a Run ends a paused one, and its Session is released.
func TestAPausedRunIsStopped(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stop      func(t *testing.T, p *pausable)
		reconnect bool
	}{
		"abort": {stop: func(t *testing.T, p *pausable) {
			if err := p.AbortSession(context.Background(), p.id); err != nil {
				t.Error(err)
			}
		}},
		"drain": {reconnect: true, stop: func(t *testing.T, p *pausable) {
			if err := p.Drain(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Drain with a paused Run = %v, want its deadline", err)
			}
		}},
		"close": {stop: func(t *testing.T, p *pausable) {
			if err := p.Close(context.Background()); err != nil {
				t.Error(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPausable(t, memStore(), func(cfg *host.Config) { cfg.DrainTimeout = 30 * time.Millisecond })
			done, _ := p.pauseBeforeTool(t, "user")
			tc.stop(t, p)
			response := settled(t, done)
			if response.Result.Status == core.RunStatusCompleted || p.tool.Calls() != 0 || (response.Reconnect != nil) != tc.reconnect {
				t.Fatalf("the stopped Run = %+v, reconnect %v, after %d Tool runs", response.Result, response.Reconnect, p.tool.Calls())
			}
			if runs := p.ActiveRuns(); runs != 0 {
				t.Fatalf("%d Runs are left", runs)
			}
			if name != "close" && response.Result.Status != core.RunStatusCanceled {
				t.Fatalf("status = %q, want canceled", response.Result.Status)
			}
		})
	}
}

// slowLoad holds the first Load after hold is set until proceed closes.
type slowLoad struct {
	parts
	mu      sync.Mutex
	entered chan struct{}
	proceed chan struct{}
}

func (s *slowLoad) Load(ctx context.Context, id string) (record.Loaded, error) {
	s.mu.Lock()
	entered := s.entered
	s.entered = nil
	s.mu.Unlock()
	if entered != nil {
		close(entered)
		<-s.proceed
	}
	return s.parts.Load(ctx, id)
}

// A pause of a Run that is admitted and still loads its Session holds that Run
// once it starts, instead of finding no Run.
func TestAPauseReachesARunThatIsStarting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	slow := &slowLoad{parts: partsOf(memStore()), proceed: make(chan struct{})}
	p := newPausable(t, asStore(slow))
	entered := make(chan struct{})
	slow.mu.Lock()
	slow.entered = entered
	slow.mu.Unlock()
	done := p.run(ctx)
	waitChan(t, "the Run to load its Session", entered)

	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := p.PauseSession(short, p.id, "", "user"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("PauseSession past its ctx = %v, want its deadline", err)
	}
	paused := make(chan core.PauseState, 1)
	go func() {
		state, err := p.PauseSession(ctx, p.id, "", "user")
		if err != nil {
			t.Errorf("PauseSession of a Run that starts = %v", err)
		}
		paused <- state
	}()
	close(slow.proceed)
	state := <-paused
	p.release()
	waitFor(t, func() bool { now, err := p.PauseState(ctx, p.id); return err != nil || now.Waiting })
	if p.tool.Calls() != 0 {
		t.Fatal("the paused Run ran its Tool")
	}
	if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	if response := settled(t, done); response.Result.RunID != state.RunID || response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the Run = %+v, want %q completed", response.Result, state.RunID)
	}
}

// A caller the store refuses can neither pause a Run, nor resume it, nor see
// how it stands.
func TestARefusedCallerCannotPause(t *testing.T) {
	t.Parallel()
	p := newPausable(t, asStore(guarded{partsOf(memStore())}))
	done, state := p.pauseBeforeTool(t, "user")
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

var errProviderDown = models.ErrorOf(models.CodeModelFailure, "provider down")

// failing is a Session whose first model call fails with err, or answers with
// none, once release is called, and whose others answer. onCall, set before the
// Runs, is called in each of those with its number, and an error of it is the
// call's.
type failing struct {
	*host.Runner
	id      string
	model   *testkit.FuncModel
	release func()
	onCall  func(call int) error
}

func newFailing(t *testing.T, err error, runTimeout time.Duration, mutate ...func(*host.Config)) *failing {
	t.Helper()
	gate := make(chan struct{})
	f := &failing{release: sync.OnceFunc(func() { close(gate) })}
	f.model = testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		call, failure := f.model.Calls(), err
		if call == 1 {
			<-gate
		} else {
			failure = nil
			if f.onCall != nil {
				failure = f.onCall(call)
			}
		}
		if failure != nil {
			return nil, failure
		}
		return testkit.Text("answer"), nil
	})
	f.Runner = newRunnerOn(t, memStore(), profile.AgentProfile{Name: "a", Model: f.model, RunTimeout: runTimeout}, append([]func(*host.Config){func(cfg *host.Config) { cfg.Heartbeat = steadyLiveness }}, mutate...)...)
	t.Cleanup(f.release)
	s, createErr := f.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "a"})
	if createErr != nil {
		t.Fatal(createErr)
	}
	f.id = s.ID
	return f
}

// start starts a Run on a goroutine of its own and gives its response.
func (f *failing) start(prompt string) chan host.RunResponse {
	done := make(chan host.RunResponse, 1)
	go func() {
		response, _ := f.Run(context.Background(), host.RunRequest{SessionID: f.id, Prompt: prompt})
		done <- response
	}()
	return done
}

// pauseAndSteer starts a Run, and pauses it under keys and sends it a Steer
// during its model call.
func (f *failing) pauseAndSteer(t *testing.T, keys ...string) (done chan host.RunResponse, run models.RunID) {
	t.Helper()
	ctx := context.Background()
	done = f.start("go")
	waitFor(t, func() bool { return f.model.Calls() == 1 })
	for _, key := range keys {
		state, err := f.PauseSession(ctx, f.id, "", key)
		if err != nil {
			t.Fatal(err)
		}
		run = state.RunID
	}
	if sent, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Text: "steer"}); err != nil || !sent.Queued {
		t.Fatalf("Send = %+v, %v; want queued", sent, err)
	}
	return done, run
}

// awaitWaiting waits until the Run going waits, and returns how it stands.
func (f *failing) awaitWaiting(t *testing.T) (state core.PauseState) {
	t.Helper()
	waitFor(t, func() bool {
		var err error
		state, err = f.PauseState(context.Background(), f.id)
		return err == nil && state.Waiting
	})
	return state
}

// A Run that fails while it is paused leaves its messages to a Run that starts
// paused under the same keys: nothing calls the model until each is released,
// by the ID of the Run it was made on or of the one it holds now.
func TestAPauseHoldsTheRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	done, first := f.pauseAndSteer(t, "parent", "user")
	f.release()
	if response := settled(t, done); response.Result.Status != core.RunStatusFailed || response.Result.RunID != first || !models.IsCode(response.Result.Error, models.CodeModelFailure) {
		t.Fatalf("the paused Run = %+v, want %q failed as its model did", response.Result, first)
	}
	state := f.awaitWaiting(t)
	second := state.RunID
	if second == first || !slices.Equal(state.Keys, []string{"parent", "user"}) || f.model.Calls() != 1 {
		t.Fatalf("the Run that follows %q = %+v after %d model calls, want another one paused after 1", first, state, f.model.Calls())
	}
	if got, want := transcriptOf(t, f.Runner, f.id), []string{"user:go", "user:steer"}; !equal(got, want) {
		t.Fatalf("transcript of the waiting Run = %v, want %v", got, want)
	}
	if _, err := f.ResumeSession(ctx, f.id, "", "user"); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("a resume that names no Run = %v, want invalid_argument", err)
	}

	state, err := f.ResumeSession(ctx, f.id, first, "user")
	if err != nil || state.RunID != second || !slices.Equal(state.Keys, []string{"parent"}) || !state.Waiting {
		t.Fatalf("ResumeSession under the ID of the first Run = %+v, %v; want %q held by parent", state, err, second)
	}
	// Once released, a key is that of the Run going: a late resume of the first
	// Run leaves it alone.
	if _, err := f.PauseSession(ctx, f.id, second, "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("a late resume of the first Run = %v, want ErrNoRun", err)
	}
	for _, key := range []string{"parent", "user"} {
		if f.model.Calls() != 1 {
			t.Fatalf("the model was called with %q still held", key)
		}
		if _, err := f.ResumeSession(ctx, f.id, second, key); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if response := settled(t, f.start("next")); response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("an unrelated Run = %+v, want completed and not paused", response.Result)
	}
	want := []string{"user:go", "user:steer", "assistant:answer", "user:next", "assistant:answer"}
	if got := transcriptOf(t, f.Runner, f.id); !equal(got, want) || f.model.Calls() != 3 {
		t.Fatalf("after %d model calls the transcript = %v, want %v", f.model.Calls(), got, want)
	}
}

// A Run that follows paused ends as any paused Run does: it is not left going.
func TestAPausedRunThatFollowsIsStopped(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		timeout time.Duration
		stop    func(*failing) error
		want    core.RunStatus
	}{
		"abort":    {0, func(f *failing) error { return f.AbortSession(context.Background(), f.id) }, core.RunStatusCanceled},
		"deadline": {500 * time.Millisecond, func(*failing) error { return nil }, core.RunStatusDeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, tc.timeout)
			done, first := f.pauseAndSteer(t, "user")
			f.release()
			settled(t, done)
			if state := f.awaitWaiting(t); state.RunID == first {
				t.Fatalf("no Run followed %q", first)
			}
			if err := tc.stop(f); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
			events, err := f.Events(context.Background(), f.id)
			if err != nil {
				t.Fatal(err)
			}
			var last core.RunEnded
			for _, event := range events {
				if ended, ok := event.(core.RunEnded); ok {
					last = ended
				}
			}
			if last.Status != tc.want || f.model.Calls() != 1 {
				t.Fatalf("the Run that followed ended as %q after %d model calls, want %q after 1", last.Status, f.model.Calls(), tc.want)
			}
		})
	}
}

// A resume that comes between two Runs releases the one that follows: no pause
// is left that its caller has lifted already.
func TestAResumeBetweenTwoRunsReleasesTheNext(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*host.Runner, func()){
		"still attached": (*host.Runner).SetBeforeDetach,
		"detached":       (*host.Runner).SetBeforeRelease,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0)
			hold := newHold()
			set(f.Runner, hold.hook)
			done, first := f.pauseAndSteer(t, "user")
			f.release()
			waitChan(t, "the Run to settle", hold.reached)
			resumed := make(chan error, 1)
			go func() {
				_, err := f.ResumeSession(context.Background(), f.id, first, "user")
				resumed <- err
			}()
			if name == "still attached" {
				if err := <-resumed; err != nil {
					t.Fatalf("ResumeSession = %v", err)
				}
				resumed <- nil
			}
			close(hold.proceed)
			if err := <-resumed; err != nil {
				t.Fatalf("ResumeSession = %v", err)
			}
			settled(t, done)
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
			if want := []string{"user:go", "user:steer", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
				t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
			}
		})
	}
}

// A Steer that comes while a Run waits on a request nothing shortens is
// answered by the Run that follows, once the user resumes.
func TestASteerOfARefusedPausedRunIsAnswered(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, &wire.Error{Overflow: true}, 0)
	done, run := f.pauseAndSteer(t, "user")
	f.release()
	f.awaitWaiting(t)
	if _, err := f.ResumeSession(ctx, f.id, run, "user"); err != nil {
		t.Fatal(err)
	}
	if response := settled(t, done); response.Result.Status != core.RunStatusFailed || !models.IsCode(response.Result.Error, models.CodeContextOverflow) {
		t.Fatalf("the refused Run = %+v, want failed as refused", response.Result)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) || f.model.Calls() != 2 {
		t.Fatalf("after %d model calls the transcript = %v, want %v", f.model.Calls(), transcriptOf(t, f.Runner, f.id), want)
	}
}

// A Run that saves nothing makes no write that would fail once the Runner is
// closed, so a pause must not hold it then: neither one that comes after the
// close, nor one that comes during it.
func TestNoPauseOutlivesTheRunner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("after", func(t *testing.T) {
		t.Parallel()
		p := newPausable(t, memStore())
		done := p.runUnsaved(t)
		if err := p.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if state, err := p.PauseSession(ctx, p.id, "", "user"); !errors.Is(err, host.ErrNoRun) {
			t.Errorf("PauseSession of a closed Runner = %+v, %v; want ErrNoRun", state, err)
		}
		p.release()
		if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
			t.Fatalf("the Run = %+v, want completed", response.Result)
		}
	})
	t.Run("during", func(t *testing.T) {
		t.Parallel()
		for range 50 {
			p := newPausable(t, memStore())
			done := p.runUnsaved(t)
			var both sync.WaitGroup
			both.Go(func() { _, _ = p.PauseSession(ctx, p.id, "", "user") })
			both.Go(func() { _ = p.Close(ctx) })
			both.Wait()
			p.release()
			settled(t, done)
		}
	})
}

// A pause that names no Run and comes while one is ending holds the Run that
// follows it, or finds none. One that names the ending Run is refused at once.
func TestAPauseOfARunThatIsEndingHoldsTheNext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, followed := range []bool{true, false} {
		t.Run(fmt.Sprintf("followed=%t", followed), func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0)
			hold := newHold()
			f.SetBeforeDetach(hold.hook)
			var done chan host.RunResponse
			if followed {
				done, _ = f.pauseAndSteer(t)
			} else {
				done = f.start("go")
			}
			waitFor(t, func() bool { return f.model.Calls() == 1 })
			going, err := f.PauseState(ctx, f.id)
			if err != nil {
				t.Fatal(err)
			}
			f.release()
			waitChan(t, "the Run to settle", hold.reached)

			if _, err := f.PauseSession(ctx, f.id, going.RunID, "user"); !errors.Is(err, host.ErrNoRun) {
				t.Fatalf("PauseSession of the ending Run by its ID = %v, want ErrNoRun", err)
			}
			short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel()
			if _, err := f.PauseSession(short, f.id, "", "user"); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("PauseSession past its ctx = %v, want its deadline", err)
			}
			type answer struct {
				state core.PauseState
				err   error
			}
			paused := make(chan answer, 1)
			go func() {
				state, err := f.PauseSession(ctx, f.id, "", "user")
				paused <- answer{state, err}
			}()
			close(hold.proceed)
			got := <-paused
			settled(t, done)
			if !followed {
				if !errors.Is(got.err, host.ErrNoRun) {
					t.Fatalf("PauseSession with no Run to follow = %+v, %v; want ErrNoRun", got.state, got.err)
				}
				return
			}
			if got.err != nil || got.state.RunID == going.RunID || !slices.Equal(got.state.Keys, []string{"user"}) {
				t.Fatalf("PauseSession = %+v, %v; want the Run after %q paused", got.state, got.err, going.RunID)
			}
			if _, err := f.ResumeSession(ctx, f.id, got.state.RunID, "user"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
		})
	}
}

// The pause of a Run that nothing follows ends with it: neither a Run that
// failed nor one that was stopped leaves a key to a later Run.
func TestAPauseEndsWithARunThatNothingFollows(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]bool{"failed": false, "stopped": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newFailing(t, errProviderDown, 0)
			var done chan host.RunResponse
			var first models.RunID
			if stop {
				done, first = f.pauseAndSteer(t, "user")
				if err := f.AbortSession(ctx, f.id); err != nil {
					t.Fatal(err)
				}
			} else {
				done = f.start("go")
				waitFor(t, func() bool { return f.model.Calls() == 1 })
				state, err := f.PauseSession(ctx, f.id, "", "user")
				if err != nil {
					t.Fatal(err)
				}
				first = state.RunID
			}
			f.release()
			settled(t, done)
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
			if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
				t.Fatalf("ResumeSession of the Run that is over = %v, want ErrNoRun", err)
			}
			if response := settled(t, f.start("next")); response.Result.Status != core.RunStatusCompleted || f.model.Calls() != 2 {
				t.Fatalf("the next Run = %+v after %d model calls, want completed and not paused", response.Result, f.model.Calls())
			}
		})
	}
}

// Another Run that waits for the Session goes before the Run that follows a
// paused one. The keys of that following Run are released all the while it
// waits: a resume is not lost to the Run going in between, and nothing is left
// paused that its caller has lifted.
func TestAResumeReachesARunThatWaitsBehindAnother(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, when := range []string{"before the other Run", "during the other Run"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
			hold, other := newHold(), newHold()
			f.SetBeforeRelease(hold.hook)
			f.onCall = func(call int) error {
				if call == 2 {
					other.hook()
				}
				return nil
			}
			sub, err := f.SubscribeInstance(ctx)
			if err != nil {
				t.Fatal(err)
			}
			events := testkit.RecordSubscription(sub)
			done, first := f.pauseAndSteer(t, "user")
			waiting := f.start("other")
			if !events.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
				t.Fatal("the other Run does not wait for the Session")
			}
			resume := func() {
				t.Helper()
				ctx, cancel := context.WithTimeout(ctx, time.Second)
				defer cancel()
				if state, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil || state.RunID != "" {
					t.Errorf("ResumeSession of the Run that is over = %+v, %v; want its key released and no Run", state, err)
				}
				if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
					t.Errorf("a second ResumeSession = %v, want ErrNoRun", err)
				}
			}
			f.release()
			waitChan(t, "the paused Run to be over", hold.reached)
			if when == "before the other Run" {
				resume()
			}
			close(hold.proceed)
			waitChan(t, "the other Run to call the model", other.reached)
			if when == "during the other Run" {
				resume()
			}
			close(other.proceed)
			settled(t, done)
			if response := settled(t, waiting); response.Result.Status != core.RunStatusCompleted {
				t.Fatalf("the other Run = %+v, want completed", response.Result)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
			want := []string{"user:go", "user:other", "assistant:answer", "user:steer", "assistant:answer"}
			if got := transcriptOf(t, f.Runner, f.id); !equal(got, want) {
				t.Fatalf("transcript = %v, want %v", got, want)
			}
		})
	}
}

// A resume that comes at any moment of the change from one Run to the next, with
// another Run between them, releases its key: no following Run stays paused.
func TestAResumeIsNeverLost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := range 40 {
		f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
		done, first := f.pauseAndSteer(t, "user")
		waiting := f.start("other")
		f.release()
		time.Sleep(time.Duration(i) * 50 * time.Microsecond)
		if _, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil {
			t.Fatalf("round %d: ResumeSession = %v", i, err)
		}
		settled(t, done)
		settled(t, waiting)
		waitFor(t, func() bool { return f.ActiveRuns() == 0 })
		if f.model.Calls() != 3 {
			t.Fatalf("round %d: %d model calls, want one for each of the 3 Runs", i, f.model.Calls())
		}
	}
}

// A paused Run whose reply ends it completes, and a message that came too late
// for it starts a Run that is paused as it was.
func TestAPauseOfACompletedRunHoldsTheRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, nil, 0)
	hold := newHold()
	f.SetBeforeDetach(hold.hook)
	done := f.start("go")
	waitFor(t, func() bool { return f.model.Calls() == 1 })
	paused, err := f.PauseSession(ctx, f.id, "", "user")
	if err != nil {
		t.Fatal(err)
	}
	f.release()
	waitChan(t, "the Run to settle", hold.reached)
	if sent, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Text: "late"}); err != nil || !sent.Queued {
		t.Fatalf("Send = %+v, %v; want queued", sent, err)
	}
	close(hold.proceed)
	if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the paused Run = %+v, want completed", response.Result)
	}
	state := f.awaitWaiting(t)
	if state.RunID == paused.RunID || !slices.Equal(state.Keys, []string{"user"}) || f.model.Calls() != 1 {
		t.Fatalf("the Run that follows %q = %+v after %d model calls, want paused after 1", paused.RunID, state, f.model.Calls())
	}
	if after, err := f.ResumeSession(ctx, f.id, paused.RunID, "user"); err != nil || after.RunID != state.RunID || len(after.Keys) != 0 {
		t.Fatalf("ResumeSession = %+v, %v; want %q released", after, err, state.RunID)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "assistant:answer", "user:late", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// Each Run of a chain that fails while it is paused leaves the pause to the
// next, under the key as it was held last: the ID of a Run whose hold was lifted
// has no say any more.
func TestAPauseGoesDownAChainOfRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	calling, fail := newHold(), errors.New("provider down again")
	f.onCall = func(call int) error {
		if call > 2 {
			return nil
		}
		calling.hook()
		return fail
	}
	done, first := f.pauseAndSteer(t, "user")
	f.release()
	settled(t, done)
	second := f.awaitWaiting(t).RunID
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil {
		t.Fatal(err)
	}
	waitChan(t, "the second Run to call the model", calling.reached)
	if state, err := f.PauseSession(ctx, f.id, second, "user"); err != nil || state.RunID != second {
		t.Fatalf("PauseSession = %+v, %v", state, err)
	}
	if _, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Text: "steer 2"}); err != nil {
		t.Fatal(err)
	}
	close(calling.proceed)
	var third core.PauseState
	waitFor(t, func() bool {
		var err error
		third, err = f.PauseState(ctx, f.id)
		return err == nil && third.Waiting && third.RunID != second
	})
	if !slices.Equal(third.Keys, []string{"user"}) || f.model.Calls() != 2 {
		t.Fatalf("the third Run = %+v after %d model calls, want paused after 2", third, f.model.Calls())
	}
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("a resume by the first Run, whose hold was lifted = %v, want ErrNoRun", err)
	}
	if state, err := f.ResumeSession(ctx, f.id, second, "user"); err != nil || state.RunID != third.RunID || len(state.Keys) != 0 {
		t.Fatalf("ResumeSession by the second Run = %+v, %v; want %q released", state, err, third.RunID)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "user:steer 2", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// Close stops a paused Run though a message to it is stuck in the store.
func TestCloseDoesNotWaitBehindAStalledMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newKindGate(memStore(), core.EventKindMessageQueued)
	queued := st.holds[core.EventKindMessageQueued]
	p := newPausable(t, asStore(st))
	done, _ := p.pauseBeforeTool(t, "user")
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, _ = p.Send(ctx, host.MessageRequest{SessionID: p.id, Text: "steer"})
	}()
	waitChan(t, "the message to be stuck in the store", queued.entered)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = p.Close(ctx)
	}()
	waitChan(t, "Close to return", closed)
	close(queued.proceed)
	waitChan(t, "Send to return", sent)
	if response := settled(t, done); response.Result.Status == core.RunStatusCompleted || p.tool.Calls() != 0 {
		t.Fatalf("the paused Run = %+v after %d Tool runs, want stopped before its Tool", response.Result, p.tool.Calls())
	}
}

// Once a Runner closes, a paused Run that saves nothing ends where it waits: no
// pause and no resume changes that, whether it comes between the close and the
// stop of the Run, or saw the Runner open right before.
func TestNoCallChangesAPauseOnceTheRunnerCloses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	calls := map[string]func(*pausable, models.RunID) error{
		"pause": func(p *pausable, _ models.RunID) error {
			_, err := p.PauseSession(ctx, p.id, "", "user")
			return err
		},
		"resume": func(p *pausable, run models.RunID) error {
			_, err := p.ResumeSession(ctx, p.id, run, "user")
			return err
		},
	}
	for name, call := range calls {
		for _, seenOpen := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, seen open=%t", name, seenOpen), func(t *testing.T) {
				t.Parallel()
				p := newPausable(t, memStore())
				// A Tool that is let go by mistake ends only with its Run.
				p.tool.Handler = func(ctx context.Context, _ models.ToolUse) (models.ToolResult, error) {
					<-ctx.Done()
					return models.ToolResult{}, ctx.Err()
				}
				done := p.runUnsaved(t)
				var run models.RunID
				if name == "resume" {
					state, err := p.PauseSession(ctx, p.id, "", "user")
					if err != nil {
						t.Fatal(err)
					}
					run = state.RunID
					p.release()
					waitFor(t, func() bool { state, _ := p.PauseState(ctx, p.id); return state.Waiting })
				}
				closing, closed := newHold(), make(chan struct{})
				p.SetClosing(closing.hook)
				closeIt := func() {
					go func() { defer close(closed); _ = p.Close(ctx) }()
					<-closing.reached
				}
				if seenOpen {
					p.SetBeforePause(sync.OnceFunc(closeIt))
				} else {
					closeIt()
				}
				if err := call(p, run); !errors.Is(err, host.ErrNoRun) {
					t.Errorf("a call on a Runner that closes = %v, want ErrNoRun", err)
				}
				if p.tool.Calls() != 0 {
					t.Error("the Tool ran once the Runner closed")
				}
				close(closing.proceed)
				waitChan(t, "Close to return", closed)
				if name == "pause" {
					// Nothing pauses the Run, and Close leaves it to its end.
					p.tool.Handler = nil
					p.release()
					if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
						t.Fatalf("the unpaused Run = %+v, want completed", response.Result)
					}
					return
				}
				p.release()
				if response := settled(t, done); response.Result.Status != core.RunStatusCanceled {
					t.Fatalf("the Run = %+v, want stopped", response.Result)
				}
				if p.tool.Calls() != 0 {
					t.Error("the Tool of the paused Run ran")
				}
			})
		}
	}
	t.Run("duplicate resume on unpaused run", func(t *testing.T) {
		t.Parallel()
		p := newPausable(t, memStore())
		done := p.runUnsaved(t)
		state, err := p.PauseState(ctx, p.id)
		if err != nil {
			t.Fatal(err)
		}
		closing, closed := newHold(), make(chan struct{})
		p.SetClosing(closing.hook)
		p.SetBeforePause(sync.OnceFunc(func() {
			go func() { defer close(closed); _ = p.Close(ctx) }()
			<-closing.reached
		}))
		if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); !errors.Is(err, host.ErrNoRun) {
			t.Errorf("duplicate resume during Close = %v, want ErrNoRun", err)
		}
		close(closing.proceed)
		waitChan(t, "Close to return", closed)
		p.release()
		if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
			t.Fatalf("an unpaused Run hit by a late resume during Close = %+v, want completed", response.Result)
		}
	})
}

// An abort that names a Run comes too late once that Run has settled, though its
// live Session is still attached: it says so, and leaves the messages of the Run,
// and the pause of the one that follows with them, alone.
func TestAnAbortOfASettledRunLeavesTheNextAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	hold := newHold()
	f.SetBeforeDetach(hold.hook)
	done, first := f.pauseAndSteer(t, "user")
	f.release()
	waitChan(t, "the Run to settle", hold.reached)
	if err := f.AbortSession(ctx, f.id, host.AbortRun(first)); !errors.Is(err, host.ErrNoRun) {
		t.Errorf("AbortRun of the settled Run = %v, want ErrNoRun", err)
	}
	close(hold.proceed)
	settled(t, done)
	state := f.awaitWaiting(t)
	if state.RunID == first || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("the Run that follows %q = %+v, want paused", first, state)
	}
	if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// An Interrupt that a settled Run refuses goes to the Run that follows as soon as
// that one takes messages. It does not wait for that Run to end, which a paused
// one does not before its resume.
func TestARefusedInterruptReachesThePausedRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	detach, release := newHold(), newHold()
	f.SetBeforeDetach(detach.hook)
	f.SetBeforeRelease(release.hook)
	done, first := f.pauseAndSteer(t, "user")
	f.release()
	waitChan(t, "the Run to settle", detach.reached)
	type answer struct {
		result host.MessageResult
		err    error
	}
	answered := make(chan answer, 1)
	go func() {
		result, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Kind: host.MessageKindInterrupt, Text: "interrupt"})
		answered <- answer{result, err}
	}()
	// The settled Run refuses the Interrupt without an Event to wait for.
	time.Sleep(20 * time.Millisecond)
	close(detach.proceed)
	waitChan(t, "the Run to be detached", release.reached)
	close(release.proceed)
	settled(t, done)
	select {
	case got := <-answered:
		if got.err != nil || !got.result.Queued {
			t.Fatalf("Send = %+v, %v; want queued", got.result, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the Interrupt waits for the end of the paused Run")
	}
	state := f.awaitWaiting(t)
	if state.RunID == first || f.model.Calls() != 1 {
		t.Fatalf("the Run that follows %q = %+v after %d model calls, want paused after 1", first, state, f.model.Calls())
	}
	if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "user:interrupt", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// A message that is stuck in the store holds up no call for the pause of its
// Run.
func TestPauseCallsDoNotWaitBehindAStalledMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newKindGate(memStore(), core.EventKindMessageQueued)
	queued := st.holds[core.EventKindMessageQueued]
	p := newPausable(t, asStore(st))
	done, state := p.pauseBeforeTool(t, "user")
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, _ = p.Send(ctx, host.MessageRequest{SessionID: p.id, Text: "steer"})
	}()
	waitChan(t, "the message to be stuck in the store", queued.entered)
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
	case <-time.After(2 * time.Second):
		t.Error("the pause calls wait behind the message")
	}
	close(queued.proceed)
	waitChan(t, "the pause calls to answer", answered)
	waitChan(t, "Send to return", sent)
	if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	settled(t, done)
}

// onRead calls what a caller put in its ctx as the store answers its read.
type onRead struct{ parts }

type onReadKey struct{}

func (s onRead) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	entries, err := s.parts.Log(ctx, id, after, limit)
	if call, ok := ctx.Value(onReadKey{}).(func()); ok {
		call()
	}
	return entries, err
}

// A call whose ctx has ended changes no pause: its caller is told that it failed.
func TestACallThatEndedChangesNoPause(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPausable(t, asStore(onRead{partsOf(memStore())}))
	done, state := p.pauseBeforeTool(t, "user")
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

// A pause that names no Run holds the Run that goes next, also when it comes as
// one ends and another request's Run goes before the one that follows it.
func TestAPauseBetweenTwoRunsHoldsTheOneThatGoesNext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, set := range map[string]func(*host.Runner, func()){
		"still attached": (*host.Runner).SetBeforeDetach,
		"detached":       (*host.Runner).SetBeforeRelease,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
			hold, other := newHold(), newHold()
			f.onCall = func(call int) error {
				if call == 2 {
					other.hook()
				}
				return nil
			}
			set(f.Runner, hold.hook)
			sub, err := f.SubscribeInstance(ctx)
			if err != nil {
				t.Fatal(err)
			}
			events := testkit.RecordSubscription(sub)
			done, _ := f.pauseAndSteer(t)
			waiting := f.start("other")
			if !events.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
				t.Fatal("the other Run does not wait for the Session")
			}
			f.release()
			waitChan(t, "the Run to settle", hold.reached)
			short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel()
			if _, err := f.PauseSession(short, f.id, "", "user"); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("PauseSession past its ctx = %v, want its deadline", err)
			}
			paused := make(chan core.PauseState, 1)
			go func() {
				state, err := f.PauseSession(ctx, f.id, "", "user")
				if err != nil {
					t.Errorf("PauseSession = %v", err)
				}
				paused <- state
			}()
			// The call is on its way: it looked for a Run before the next one goes.
			time.Sleep(20 * time.Millisecond)
			close(hold.proceed)
			state := <-paused
			close(other.proceed)
			if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
				t.Fatal(err)
			}
			settled(t, done)
			if response := settled(t, waiting); response.Result.RunID != state.RunID || response.Result.Status != core.RunStatusCompleted {
				t.Errorf("the pause held %q, want the Run that went next, %+v", state.RunID, response.Result)
			}
			waitFor(t, func() bool { return f.ActiveRuns() == 0 })
		})
	}
}

// A Run that ends while a call for the pause of the Session reads the store is
// not the one it answers for: another request's Run goes by then, and the one
// that follows the first is still to come.
func TestAPauseCallAnswersForTheRunGoingAfterItsRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0, func(cfg *host.Config) {
		cfg.Bounds.Queue, cfg.Store = host.QueuePolicyWait, asStore(onRead{partsOf(cfg.Store)})
	})
	read, other := newHold(), newHold()
	f.onCall = func(call int) error {
		if call == 2 {
			other.hook()
		}
		return nil
	}
	sub, err := f.SubscribeInstance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events := testkit.RecordSubscription(sub)
	done, first := f.pauseAndSteer(t, "user")
	waiting := f.start("other")
	if !events.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
		t.Fatal("the other Run does not wait for the Session")
	}
	answered := make(chan core.PauseState, 1)
	go func() {
		state, err := f.PauseState(context.WithValue(ctx, onReadKey{}, read.hook), f.id)
		if err != nil {
			t.Errorf("PauseState = %v", err)
		}
		answered <- state
	}()
	waitChan(t, "the call to read the store", read.reached)
	f.release()
	settled(t, done)
	waitChan(t, "the other Run to call the model", other.reached)
	close(read.proceed)
	var state core.PauseState
	select {
	case state = <-answered:
	case <-time.After(2 * time.Second):
		t.Error("PauseState waits for a Run that waits itself")
	}
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil {
		t.Error(err)
	}
	close(other.proceed)
	if response := settled(t, waiting); response.Result.RunID != state.RunID || len(state.Keys) != 0 {
		t.Errorf("PauseState = %+v, want the Run going, %q, not paused", state, response.Result.RunID)
	}
	waitFor(t, func() bool { return f.ActiveRuns() == 0 })
}
