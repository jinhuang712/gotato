package harness

import (
	"context"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// A Prompt answers 202 at admission, and its Run completes after the
// client's request is long gone.
func TestAPromptRunsOnAfterItsRequestEnds(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hello"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s, want 202", status, code)
	}
	r.server.CloseClientConnections()
	release()
	testkit.Eventually(t, "a completed run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
}

// A Prompt is refused before admission with the runtime's status and code.
func TestAPromptIsRefusedBeforeAdmission(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	r := newRig(t, model, nil)
	defer release()
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "   "}); status != http.StatusBadRequest || code != string(models.CodeInvalidArgument) {
		t.Errorf("blank prompt = %d %s, want 400 invalid_argument", status, code)
	}
	if status, _ := r.prompt("missing", contract.Prompt{Text: "hi"}); status != http.StatusNotFound {
		t.Errorf("unknown session = %d, want 404", status)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("first prompt = %d, want 202", status)
	}
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusConflict || code != string(models.CodeBusy) {
		t.Errorf("second prompt = %d %s, want 409 busy", status, code)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "no-such-model"}); status != http.StatusBadRequest {
		t.Errorf("unknown model = %d, want 400", status)
	}
}

// With no key and no NewModel a Prompt is refused, and the rest still works.
func TestNoKeyRefusesOnlyPrompts(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil, func(cfg *testConfig) { cfg.NewModel, cfg.Getenv = nil, testEnv{}.get })
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusBadRequest || code != contract.CodeNoKey {
		t.Errorf("prompt = %d %s, want 400 %s", status, code, contract.CodeNoKey)
	}
	if got := r.session(s.ID); got.Running {
		t.Errorf("session %+v runs with no key", got)
	}
	var catalog contract.Catalog
	if status := r.do(http.MethodGet, contract.RouteCatalog, nil, &catalog); status != http.StatusOK || catalog.KeySet {
		t.Errorf("catalog = %d key_set %v, want 200 false", status, catalog.KeySet)
	}
}

// The first line of the first prompt is the title until the Agent reports a
// better one, which the list shows at once and is stored once its Run ends.
func TestTheTitleComesFromThePromptThenFromTheAgent(t *testing.T) {
	t.Parallel()
	call := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":"Fix login"}`)}
	// The model waits until the prompt's title is read, which the reported title would replace once the Run ends.
	model, release := blocked(testkit.ToolCalls(call), testkit.Text("done"))
	defer release()
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{testkit.NewFakeTool(contract.ToolUpdateSession, "ok")}
	})
	s := r.create(t.TempDir())
	long := "The login page fails for every user who has a long password set\nsecond line"
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: long}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	stored := func() string { return r.metadata(s.ID)[contract.SessionTitle] }
	testkit.Eventually(t, "the prompt's title stored", func() bool {
		return stored() == "The login page fails for every user who has a long password…"
	})
	release()
	testkit.Eventually(t, "the first run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "the reported title", func() bool { return r.session(s.ID).Title == "Fix login" })
	testkit.Eventually(t, "the reported title stored", func() bool { return stored() == "Fix login" })
	testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "again"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d", status)
	}
	testkit.Eventually(t, "the second run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	if got := r.metadata(s.ID)[contract.SessionTitle]; got != "Fix login" {
		t.Errorf("stored title after the second run = %q, want Fix login", got)
	}
}

// Running and the Leases follow a Run held open, and the tasks.
func TestRunningAndLeases(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	tasks := &fakeTasks{}
	r := newRig(t, model, func(cfg *testConfig) { cfg.Tasks = tasks })
	defer release()
	s := r.create(t.TempDir())
	if r.session(s.ID).Running || r.h.Leases().Runs != 0 {
		t.Fatal("a session runs before any prompt")
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	if !r.session(s.ID).Running || r.h.Leases().Runs != 1 {
		t.Errorf("running %v leases %+v, want running and 1 run", r.session(s.ID).Running, r.h.Leases())
	}
	release()
	testkit.Eventually(t, "the run to end", func() bool { return !r.session(s.ID).Running && r.h.Leases().Runs == 0 })
	tasks.set(2)
	if got := r.h.Leases().Tasks; got != 2 {
		t.Errorf("tasks lease = %d, want 2", got)
	}
}

// A Message during a Run is queued; with no Run it starts one.
func TestMessagesQueueOrStartARun(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	var sent contract.Sent
	if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), contract.Message{Kind: contract.MessageInterrupt, Text: "x"}, nil); status != http.StatusConflict {
		t.Errorf("interrupt with no run = %d, want 409", status)
	}
	if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), contract.Message{Text: "start"}, &sent); status != http.StatusAccepted || sent.Queued {
		t.Fatalf("message with no run = %d %+v, want 202 not queued", status, sent)
	}
	more := contract.Message{Kind: contract.MessageSteer, Text: "more"}
	if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), more, &sent); status != http.StatusAccepted || !sent.Queued || sent.MessageID == "" {
		t.Fatalf("message during a run = %d %+v, want 202 queued", status, sent)
	}
	release()
	testkit.Eventually(t, "the run to end", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) >= 1 })
	events, err := r.h.Runner().Events(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e core.Event) bool {
		q, ok := e.(core.MessageQueued)
		return ok && string(q.MessageID) == sent.MessageID
	}) {
		t.Errorf("no message_queued for %s", sent.MessageID)
	}
}

// Pin is called with the workspace before each Run and released once after.
func TestPinWrapsEachRun(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("done"))
	var mu sync.Mutex
	var log []string
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Registry = pinsWith(func(_ models.SessionID, workspace string) (func(), error) {
			mu.Lock()
			defer mu.Unlock()
			log = append(log, "pin "+workspace)
			return func() {
				mu.Lock()
				defer mu.Unlock()
				log = append(log, "release")
			}, nil
		})
	})
	dir := t.TempDir()
	s := r.create(dir)
	for i := range 2 {
		if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
			t.Fatalf("prompt %d = %d", i, status)
		}
		testkit.Eventually(t, "the run and its admission to end", func() bool { return r.h.Leases().Runs == 0 })
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"pin " + s.Workspace, "release", "pin " + s.Workspace, "release"}
	if !slices.Equal(log, want) {
		t.Errorf("pins = %q, want %q", log, want)
	}
	if got, err := r.h.Workspace(models.SessionID(s.ID)); err != nil || got != s.Workspace {
		t.Errorf("Workspace = %q %v, want %q", got, err, s.Workspace)
	}
	if _, err := os.Stat(s.Workspace); err != nil {
		t.Errorf("workspace %q: %v", s.Workspace, err)
	}
}

func TestLaunchReleasesPinsWhenRunnerRefusesBeforeAdmission(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	s := r.create(t.TempDir())
	if err := r.h.reserve(s.ID); err != nil {
		t.Fatal(err)
	}
	var releases atomic.Int32
	_, err := r.h.launch(host.RunRequest{SessionID: s.ID}, func() { releases.Add(1) }, nil)
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("launch without a prompt = %v, want invalid_argument", err)
	}
	r.h.sessions.wg.Wait()
	if count := releases.Load(); count != 1 {
		t.Fatalf("released %d times, want once", count)
	}
	if r.h.isRunning(s.ID) {
		t.Error("the refused launch still holds its reservation")
	}
}

// When a Run ends just before POST RouteMessages reaches Runner.Send, an
// interrupt fails 409 no_run without starting a fallback Run, unknown kinds
// fail 400 before touching Runner, and a steer falls back to a managed Run
// without double-uploading attachments.
func TestMessageQueueMissRaceGuards(t *testing.T) {
	t.Parallel()
	var saves atomic.Int32
	model := testkit.NewFakeModel(testkit.Text("managed"))
	var r *rig
	var s contract.SessionInfo
	r = newRig(t, model, func(cfg *testConfig) {
		cfg.Attachments = funcAttachmentStore{
			put: func(_ context.Context, _ string, _ []byte) (string, error) {
				saves.Add(1)
				// The marked Run lets go only now, after the message was taken for it.
				r.h.unreserve(s.ID)
				return "blob-1", nil
			},
		}
	})
	s = r.create("ws")

	// The race where a Run that left the Runner is still marked here.
	if err := r.h.reserve(s.ID); err != nil {
		t.Fatal(err)
	}
	r.h.runStarted(s.ID, "ended-run")

	if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), contract.Message{Kind: "bogus", Text: "hi"}, nil); status != http.StatusBadRequest {
		t.Fatalf("unknown kind while running = %d, want 400", status)
	}
	var errBody errorBody
	interrupt := contract.Message{Kind: contract.MessageInterrupt, Text: "stop"}
	if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), interrupt, &errBody); status != http.StatusConflict || errBody.Code != string(models.CodeInvalidState) {
		t.Fatalf("interrupt on missed run = %d %+v, want 409 invalid_state", status, errBody)
	}
	if got := len(model.Requests()); got != 0 {
		t.Fatalf("interrupt started %d model calls, want 0", got)
	}

	sent, err := r.h.sayFromPerson(t.Context(), s.ID, contract.Message{
		Kind:        contract.MessageSteer,
		Text:        "please read",
		Attachments: []contract.Attachment{{Label: "File #1", Data: []byte("hi")}},
	})
	if err != nil || sent.Queued {
		t.Fatalf("sayFromPerson steer fallback = %+v, %v; want Queued=false, nil", sent, err)
	}
	testkit.Eventually(t, "fallback run completed", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if got := saves.Load(); got != 1 {
		t.Fatalf("attachment saves on steer fallback = %d, want 1", got)
	}
}

// If a Session is deleted and recreated with the same ID while a prompt is in
// plan() (for example uploading attachments), startRun refuses before
// pinning the old workspace or launching onto the replacement Session.
func TestPromptAbortsWhenSessionReplacedDuringPlan(t *testing.T) {
	t.Parallel()
	wsOld, wsNew := t.TempDir(), t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	var pinnedWS atomic.Value
	model := testkit.NewFakeModel(testkit.Text("should not run"))
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Attachments = funcAttachmentStore{
			put: func(_ context.Context, _ string, _ []byte) (string, error) {
				close(entered)
				<-release
				return "blob-old", nil
			},
		}
		cfg.Registry = pinsWith(func(_ models.SessionID, ws string) (func(), error) {
			pinnedWS.Store(ws)
			return func() {}, nil
		})
	})
	var created contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{ID: "reused", Workspace: wsOld}, &created); status != http.StatusCreated {
		t.Fatalf("create old = %d", status)
	}

	promptDone := make(chan int, 1)
	go func() {
		status, _ := r.prompt("reused", contract.Prompt{
			Text:        "old [File #1]",
			Attachments: []contract.Attachment{{Label: "File #1", Data: []byte("bytes")}},
		})
		promptDone <- status
	}()
	<-entered

	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, "reused"), nil, nil); status != http.StatusOK {
		close(release)
		t.Fatalf("delete old = %d", status)
	}
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{ID: "reused", Workspace: wsNew}, &created); status != http.StatusCreated {
		close(release)
		t.Fatalf("recreate = %d", status)
	}
	close(release)

	if status := <-promptDone; status != http.StatusConflict {
		t.Fatalf("stale prompt status = %d, want 409 conflict", status)
	}
	if got := pinnedWS.Load(); got != nil {
		t.Fatalf("stale prompt pinned workspace %v", got)
	}
	if len(model.Requests()) != 0 {
		t.Fatalf("stale prompt reached model %d times", len(model.Requests()))
	}
}

type funcAttachmentStore struct {
	put func(ctx context.Context, folder string, data []byte) (string, error)
}

func (f funcAttachmentStore) Keep(ctx context.Context, folder string, file contract.Attachment) (string, error) {
	return f.put(ctx, folder, file.Data)
}

func (funcAttachmentStore) Describe(context.Context, string) (string, error) { return "file", nil }

func (funcAttachmentStore) Sweep(context.Context, func() (map[string]bool, error)) error {
	return nil
}

// fakeTasks is a TaskSource whose count of running tasks and of all tasks the
// test sets.
type fakeTasks struct {
	mu      sync.Mutex
	running int
	total   int
	// output answers TaskOutput; with none there is no task.
	output func(id string, from int64, limit int) (contract.TaskOutput, error)
	// stop answers StopTask; with none there is no task.
	stop func() error
}

// put sets how many tasks run and how many there are in all.
func (f *fakeTasks) put(running, total int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running, f.total = running, total
}

func (f *fakeTasks) set(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = n
}

func (f *fakeTasks) Tasks() []contract.TaskInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return make([]contract.TaskInfo, f.total)
}

func (f *fakeTasks) StopTask(string) error {
	f.mu.Lock()
	stop := f.stop
	f.mu.Unlock()
	if stop == nil {
		return errNoTask
	}
	return stop()
}

// stopsWith sets what a stop does.
func (f *fakeTasks) stopsWith(stop func() error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stop = stop
}

func (f *fakeTasks) TaskOutput(_ context.Context, id string, from int64, limit int) (contract.TaskOutput, error) {
	if f.output == nil {
		return contract.TaskOutput{}, errNoTask
	}
	return f.output(id, from, limit)
}

func (f *fakeTasks) Running() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}
