package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

const (
	// stoppedKind is the kind of the notice of a stopped Run.
	stoppedKind = "run_stopped"
	// stoppedText is what the notice says, as the maintainer chose it.
	stoppedText = "The last Run was stopped on request before it finished. A tool call that was running then may have taken effect in part."
)

// stop asks the Daemon to stop the Run of a Session, as a Client does, and
// returns the status.
func (r *rig) stop(id string) int {
	r.t.Helper()
	return r.do(http.MethodPost, path(contract.RuntimeRouteAbort, id), nil, nil)
}

// stopNotices counts the notices of a stopped Run that the Session's Record
// holds as handed in.
func (r *rig) stopNotices(id string) int {
	r.t.Helper()
	count := 0
	for _, event := range r.storedOf(id) {
		if queued, ok := event.(core.NoticeQueued); ok && queued.Message.Notice.Kind == stoppedKind {
			count++
		}
	}
	return count
}

// stopNoticesIn returns where the notices of a stopped Run stand among the
// messages of a request, and where its last user message does.
func stopNoticesIn(request models.ModelRequest) (notices []int, lastUser int) {
	lastUser = -1
	for i, message := range request.Messages {
		switch {
		case message.Role == models.RoleUser:
			lastUser = i
		case message.Role == models.RoleNotice && strings.HasPrefix(models.TextOf(message), "<system:"+stoppedKind+">"):
			notices = append(notices, i)
		}
	}
	return notices, lastUser
}

// toldOnce fails unless the last request of the model holds one notice of a
// stopped Run, with its text, after the prompt of the Run it is in.
func toldOnce(t *testing.T, model *testkit.FakeModel) {
	t.Helper()
	request, ok := model.LastRequest()
	if !ok {
		t.Fatal("the model was sent no request")
	}
	notices, lastUser := stopNoticesIn(request)
	if len(notices) != 1 {
		t.Fatalf("the next Run's request holds %d notices of a stopped Run, want 1", len(notices))
	}
	if notices[0] < lastUser {
		t.Errorf("the notice stands at %d, before the prompt at %d", notices[0], lastUser)
	}
	if text := models.TextOf(request.Messages[notices[0]]); !strings.Contains(text, stoppedText) {
		t.Errorf("the notice reads %q, want it to hold %q", text, stoppedText)
	}
}

// A Run the person stopped while the model wrote is told to the model of
// the Session's next Run, in one notice after that Run's prompt.
func TestAStoppedRunIsToldToTheNextRun(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("half"), testkit.Text("done"))
	defer release()
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	if status := r.stop(s.ID); status/100 != 2 {
		t.Fatalf("stop = %d", status)
	}
	testkit.Eventually(t, "the stopped run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
	testkit.Eventually(t, "the notice in the Record", func() bool { return r.stopNotices(s.ID) == 1 })
	release()
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the next run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	toldOnce(t, model)
}

// A Run stopped while a tool ran has one notice, however many times the
// stop was asked for.
func TestARunStoppedInAToolIsToldOnce(t *testing.T) {
	t.Parallel()
	running := make(chan struct{}, 1)
	tool := testkit.NewFakeTool("wait", "never")
	tool.Handler = func(ctx context.Context, _ models.ToolUse) (models.ToolResult, error) {
		running <- struct{}{}
		<-ctx.Done()
		return models.ToolResult{}, ctx.Err()
	}
	call := models.ToolCall{ID: "c1", ToolID: "wait", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("done"))
	r := newRig(t, model, func(cfg *testConfig) { cfg.Tools = []models.Tool{tool} })
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Receive(t, "the tool to be called", running)
	for range 3 {
		r.stop(s.ID)
	}
	testkit.Eventually(t, "the stopped run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
	testkit.Eventually(t, "the notice in the Record", func() bool { return r.stopNotices(s.ID) == 1 })
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the next run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	toldOnce(t, model)
	if n := r.stopNotices(s.ID); n != 1 {
		t.Errorf("3 stops of one Run left %d notices, want 1", n)
	}
}

// A Run that fails or completes was not stopped, and leaves no notice.
func TestARunThatEndsByItselfLeavesNoStopNotice(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
	model.Err = models.ErrorOf(models.CodeModelFailure, "the provider is down")
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the failed run", func() bool { return r.runsEnded(s.ID, core.RunStatusFailed) == 1 })
	testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	model.Err = nil
	for done, text := range []string{"second", "third"} {
		if status, code := r.prompt(s.ID, contract.Prompt{Text: text}); status != http.StatusAccepted {
			t.Fatalf("prompt %q = %d %s", text, status, code)
		}
		testkit.Eventually(t, "a completed run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == done+1 })
		testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	}
	if n := r.stopNotices(s.ID); n != 0 {
		t.Errorf("the Record holds %d notices of a stopped Run, and none was stopped", n)
	}
	request, _ := model.LastRequest()
	if notices, _ := stopNoticesIn(request); len(notices) != 0 {
		t.Errorf("the last request holds %d notices of a stopped Run, and none was stopped", len(notices))
	}
}

// A prompt sent as soon as the Record shows the stopped Run's end is taken,
// and the notice is kept: one, neither lost nor written twice.
func TestAPromptRightAfterAStopRunsAndTheNoticeIsKept(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("half"), testkit.Text("done"))
	defer release()
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	if status := r.stop(s.ID); status/100 != 2 {
		t.Fatalf("stop = %d", status)
	}
	release()
	testkit.Eventually(t, "the stopped run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
		t.Fatalf("a prompt right after the stop = %d %s, want 202", status, code)
	}
	testkit.Eventually(t, "the next run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "the notice in the Record", func() bool { return r.stopNotices(s.ID) == 1 })
	testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
	if n := r.stopNotices(s.ID); n != 1 {
		t.Errorf("the Record holds %d notices of the stopped Run, want 1", n)
	}
}

// gateTool blocks each sequential tool invocation on its corresponding gate
// channel (when non-nil), signaling entered before waiting.
func gateTool(gates ...<-chan struct{}) (*testkit.FakeTool, *atomic.Int32) {
	var calls atomic.Int32
	tool := testkit.NewFakeTool("gate", "block until released")
	tool.Handler = func(ctx context.Context, _ models.ToolUse) (models.ToolResult, error) {
		idx := int(calls.Add(1) - 1)
		if idx < len(gates) && gates[idx] != nil {
			select {
			case <-gates[idx]:
			case <-ctx.Done():
				return models.ToolResult{}, ctx.Err()
			}
		}
		return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}, nil
	}
	return tool, &calls
}

// A delayed abort carrying an earlier RunID must fail without stopping a later
// Run or marking the Session as human-stopped, while a matching RunID stops it.
func TestAbortWithExpectedRunIDNeverStopsLaterRun(t *testing.T) {
	t.Parallel()
	secondBlock := make(chan struct{})
	thirdBlock := make(chan struct{})
	gate, calls := gateTool(secondBlock, thirdBlock)
	model := testkit.NewFakeModel(
		testkit.Text("first"),
		testkit.ToolCalls(models.ToolCall{ID: "c2", ToolID: "gate"}),
		testkit.Text("second"),
		testkit.ToolCalls(models.ToolCall{ID: "c3", ToolID: "gate"}),
		testkit.Text("third"),
	)
	r := newRig(t, model, func(c *testConfig) { c.Tools = []models.Tool{gate} })
	s := r.create(t.TempDir())

	// Run A completes.
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("first prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "run A completes", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "run A idle", func() bool { return !r.session(s.ID).Running })
	var runA models.RunID
	for _, ev := range r.storedOf(s.ID) {
		if start, ok := ev.(core.RunStarted); ok {
			runA = start.RunID
		}
	}
	if runA == "" {
		t.Fatal("missing run A id")
	}

	// Run B starts and blocks inside gate; delayed abort naming run A must not stop B.
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "run B in gate", func() bool {
		got := r.h.sessions.runOf(s.ID)
		return got != "" && got != runA && calls.Load() == 1
	})
	abortA := "/daemon/v1/sessions/" + s.ID + "/runs/" + string(runA) + "/abort"
	if status := r.do(http.MethodPost, abortA, nil, nil); status/100 == 2 {
		t.Fatalf("stale abort for run A returned %d, want non-2xx", status)
	}
	close(secondBlock)
	testkit.Eventually(t, "run B completes unharmed", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	testkit.Eventually(t, "run B idle", func() bool { return !r.session(s.ID).Running })
	if stopped, err := r.h.isHumanStopped(t.Context(), s.ID); err != nil || stopped {
		t.Fatalf("isHumanStopped = %v (err=%v), want false", stopped, err)
	}
	if n := r.stopNotices(s.ID); n != 0 {
		t.Fatalf("stopNotices = %d, want 0", n)
	}

	// Matching run ID on Run C stops Run C cleanly.
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "third"}); status != http.StatusAccepted {
		t.Fatalf("third prompt = %d %s", status, code)
	}
	var runC models.RunID
	testkit.Eventually(t, "run C in gate", func() bool {
		runC = r.h.sessions.runOf(s.ID)
		return runC != "" && calls.Load() == 2
	})
	abortC := "/daemon/v1/sessions/" + s.ID + "/runs/" + string(runC) + "/abort"
	if status := r.do(http.MethodPost, abortC, nil, nil); status != http.StatusAccepted {
		t.Fatalf("matching abort for run C = %d, want 202", status)
	}
	close(thirdBlock)
	testkit.Eventually(t, "run C canceled", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
}

// A queued follow-on Run reuses the same admission as the Run before it.
// An abort carrying the earlier Run's ID must fail atomically at the Runner
// without stopping the follow-on Run or marking the Session as human-stopped.
func TestAbortExpectedRunNeverStopsQueuedFollowOnRun(t *testing.T) {
	t.Parallel()
	g := newGates(refuse(), answer("follow-done"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())

	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("first prompt = %d %s", status, code)
	}
	var runA models.RunID
	testkit.Eventually(t, "run A in model", func() bool {
		runA = r.h.sessions.runOf(s.ID)
		return runA != "" && g.count() == 1
	})
	if status, sent := r.send(s.ID, contract.MessageFollowUp, "follow-on"); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("queue follow-up = %d sent=%+v, want 202 queued", status, sent)
	}
	// Run A fails and the follow-up promotes to follow-on Run B under the same admission.
	g.open(0)
	testkit.Eventually(t, "run B active on reused admission", func() bool {
		got := r.h.sessions.runOf(s.ID)
		return got != "" && got != runA && g.count() == 2
	})

	// Delayed abort for Run A must fail atomically at the Runner without touching Run B.
	abortA := "/daemon/v1/sessions/" + s.ID + "/runs/" + string(runA) + "/abort"
	if status := r.do(http.MethodPost, abortA, nil, nil); status/100 == 2 {
		t.Fatalf("abort for replaced run A = %d, want non-2xx", status)
	}
	g.open(1)
	testkit.Eventually(t, "follow-on run B completes unharmed", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "session idle", func() bool { return !r.session(s.ID).Running })
	if stopped, err := r.h.isHumanStopped(t.Context(), s.ID); err != nil || stopped {
		t.Fatalf("isHumanStopped = %v (err=%v), want false", stopped, err)
	}
	if n := r.stopNotices(s.ID); n != 0 {
		t.Fatalf("stopNotices = %d, want 0", n)
	}
}

// Forwarding RouteAbortRun to an older peer Daemon that does not know the
// conditional endpoint must fail with 404 rather than hitting unscoped
// RuntimeRouteAbort and stopping the peer's current Run.
func TestAbortRunRejectedByLegacyPeerWithoutStoppingCurrentRun(t *testing.T) {
	t.Parallel()
	runDir, err := os.MkdirTemp("/tmp", "glp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runDir) })
	legacySock := filepath.Join(runDir, "legacy.sock")

	var unscopedAborted atomic.Bool
	var dataDir atomic.Value
	r := newRig(t, nil, func(c *testConfig) {
		c.Peers = func() []string { return []string{legacySock} }
	})
	dataDir.Store(r.h.cfg.DataDir)
	serveOn(t, legacySock, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case contract.RouteStatus:
			_ = json.NewEncoder(w).Encode(contract.Status{
				DataDir:   dataDir.Load().(string),
				StartedAt: r.h.started.Add(-time.Minute),
				Running:   []contract.RunningSession{{ID: "s-peer", Title: "Peer Run"}},
			})
		case "/v1/sessions/s-peer/abort":
			unscopedAborted.Store(true)
			w.WriteHeader(http.StatusAccepted)
		default:
			// Legacy daemon does not implement RouteAbortRun.
			WriteError(w, models.ErrorOf(contract.CodeNoRoute, "harness: no such route"))
		}
	}))

	status := r.do(http.MethodPost, "/daemon/v1/sessions/s-peer/runs/old-run/abort", nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("forwarded RouteAbortRun to legacy peer = %d, want 404", status)
	}
	if unscopedAborted.Load() {
		t.Fatal("forwarded RouteAbortRun triggered unscoped abort on legacy peer")
	}
}
