package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// Status, Catalog and the task routes answer from the Config.
func TestStatusCatalogAndTasks(t *testing.T) {
	t.Parallel()
	tasks := &fakeTasks{}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) {
		cfg.Tasks = tasks
		cfg.Socket = "/run/x.sock"
		cfg.Describe = func(workspace string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
			return []contract.RuleInfo{{Layer: "workspace", Path: workspace + "/AGENTS.md"}}, nil, nil
		}
	})
	var status contract.Status
	if code := r.do(http.MethodGet, contract.RouteStatus, nil, &status); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if status.PID != os.Getpid() || status.Version != "test" || status.Socket != "/run/x.sock" || status.Draining {
		t.Errorf("status = %+v", status)
	}
	var catalog contract.Catalog
	r.do(http.MethodGet, contract.RouteCatalog+"?workspace=/w", nil, &catalog)
	if !catalog.KeySet || len(catalog.Models) == 0 || len(catalog.Providers) == 0 ||
		catalog.Workspace != "/w" || len(catalog.Rules) != 1 || catalog.DefaultModel == "" {
		t.Errorf("catalog = %+v", catalog)
	}
	var list contract.TaskList
	if code := r.do(http.MethodGet, contract.RouteTasks, nil, &list); code != http.StatusOK || list.Tasks == nil {
		t.Errorf("tasks = %d %+v", code, list)
	}
	if code := r.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, nil); code != http.StatusNotFound {
		t.Errorf("stop of an unknown task = %d, want 404", code)
	}
}

// RouteShutdown answers 202 and closes Shutdown.
func TestShutdownRoute(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	select {
	case <-r.h.Shutdown():
		t.Fatal("Shutdown is closed before the request")
	default:
	}
	if code := r.do(http.MethodPost, contract.RouteShutdown, nil, nil); code != http.StatusAccepted {
		t.Errorf("shutdown = %d, want 202", code)
	}
	<-r.h.Shutdown()
}

// RouteEvents sends tasks when the count of running tasks changes.
func TestEventsNoticeTasks(t *testing.T) {
	t.Parallel()
	tasks := &fakeTasks{}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) { cfg.Tasks = tasks })
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.server.URL+contract.RouteEvents, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	kinds := make(chan string, 64)
	go readNotices(response, kinds)
	tasks.set(1)
	expect(t, kinds, contract.NoticeTasks, "on a task start")
}

// RouteEvents sends tasks when a task starts as another ends, which leaves the
// count of running tasks as it was.
func TestEventsNoticeTasksSwap(t *testing.T) {
	t.Parallel()
	tasks := &fakeTasks{}
	tasks.put(1, 1)
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) { cfg.Tasks = tasks })
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.server.URL+contract.RouteEvents, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	kinds := make(chan string, 64)
	go readNotices(response, kinds)
	tasks.put(1, 2)
	expect(t, kinds, contract.NoticeTasks, "on a task that started as another ended")
}

// Drain refuses new Prompts and ends the event streams.
func TestDrainRefusesPrompts(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	s := r.create(t.TempDir())
	if err := r.h.Drain(context.Background()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusServiceUnavailable {
		t.Errorf("prompt while draining = %d %s, want 503", status, code)
	}
}

// A tool result past a page spills into the Record.
func TestLargeResultsSpill(t *testing.T) {
	t.Parallel()
	call := models.ToolCall{ID: "c1", ToolID: "big", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("done"))
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{testkit.NewFakeTool("big", strings.Repeat("x", 100_000))}
	})
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	events, err := r.h.Runner().Events(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e core.Event) bool { _, ok := e.(core.ToolResultSpilled); return ok }) {
		t.Error("no tool_result_spilled in the Record")
	}
}

// The Daemon serves the runtime's routes that a Client calls, and answers
// every other route of the runtime's handler with 404.
func TestOnlyTheRoutesAClientCallsReachTheRuntime(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	s := r.create(t.TempDir())
	id := s.ID

	for _, tc := range []struct{ method, route string }{
		{http.MethodGet, contract.RuntimeRouteContext},
		{http.MethodPost, contract.RuntimeRouteCompact},
		{http.MethodPost, contract.RuntimeRouteAbort},
		{http.MethodGet, contract.RuntimeRouteHealth},
		{http.MethodGet, contract.RuntimeRouteReady},
	} {
		if code := r.do(tc.method, path(tc.route, id), nil, nil); code == http.StatusNotFound && !r.noSuchSession(tc.method, path(tc.route, id)) {
			t.Errorf("%s %s answered 404 as an unserved route", tc.method, tc.route)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.server.URL+path(contract.RuntimeRouteStream, id), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("GET stream = %d", response.StatusCode)
	}

	for _, tc := range []struct{ method, route string }{
		{http.MethodGet, "/v1/agents"},
		{http.MethodGet, "/v1/tasks"},
		{http.MethodPost, "/v1/sessions"},
		{http.MethodGet, "/v1/sessions"},
		{http.MethodGet, path(contract.RuntimeRouteSession, id)},
		{http.MethodPost, path("/v1/sessions/{id}/fork", id)},
		{http.MethodGet, path("/v1/sessions/{id}/events", id)},
		{http.MethodPost, path("/v1/sessions/{id}/runs", id)},
		{http.MethodPost, path("/v1/sessions/{id}/runs/stream", id)},
		{http.MethodPost, path("/v1/sessions/{id}/messages", id)},
		{http.MethodPost, path("/v1/sessions/{id}/notices", id)},
		{http.MethodPost, contract.RuntimeRouteHealth},
		{http.MethodGet, "/nowhere"},
	} {
		var body errorBody
		if code := r.do(tc.method, tc.route, nil, &body); code != http.StatusNotFound || body.Code != string(models.CodeNotFound) || body.Message != errNoRoute.Error() {
			t.Errorf("%s %s = %d %+v, want the 404 of an unserved route", tc.method, tc.route, code, body)
		}
	}
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); code >= http.StatusBadRequest {
		t.Errorf("DELETE session = %d", code)
	}
}

// noSuchSession reports whether the answer of the request is the runtime's
// 404 for a missing Session and not the Daemon's 404 for an unserved route.
func (r *rig) noSuchSession(method, route string) bool {
	r.t.Helper()
	var body errorBody
	r.do(method, route, nil, &body)
	return body.Message != errNoRoute.Error()
}

// decodeUpTo returns 413 on oversized bodies and 400 on trailing JSON tokens,
// writeError emits Retry-After when retry_after_ms is present, Handler() is
// cached, and hub coalesces distinct notice kinds without dropping any.
func TestStrictDecodeRetryAfterCachedHandlerAndHubCoalescing(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	if r.h.Handler() != r.h.Handler() {
		t.Fatal("Handler() did not reuse the cached http.Handler")
	}

	// Trailing JSON token rejected with 400.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, contract.RouteSessions, strings.NewReader(`{"workspace":"a"} {"workspace":"b"}`))
	r.h.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON = %d, want 400", rec.Code)
	}

	// Oversized JSON body returns 413 body_too_large.
	big := `{"workspace":"` + strings.Repeat("x", maxBody+10) + `"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, contract.RouteSessions, strings.NewReader(big))
	r.h.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), codeBodyTooLarge) {
		t.Fatalf("oversized JSON = %d %s, want 413 body_too_large", rec.Code, rec.Body.String())
	}

	// Retry-After header emitted from retry_after_ms detail.
	rec = httptest.NewRecorder()
	writeError(rec, &models.RuntimeError{
		Code:      models.CodeLimitExceeded,
		Message:   "slow down",
		Retryable: true,
		Details:   map[string]string{"retry_after_ms": "1500"},
	})
	if got := rec.Header().Get("Retry-After"); got != "2" {
		t.Fatalf("Retry-After = %q, want 2", got)
	}

	// Notice coalescing keeps distinct kinds even after bursty repeats.
	h := newHub(nil)
	client, ok := h.join()
	if !ok {
		t.Fatal("join failed")
	}
	defer h.leave(client)
	for range 50 {
		h.send(contract.NoticeSessions)
	}
	h.send(contract.NoticeTasks)
	kinds, alive := client.drain()
	if !alive || !slices.Equal(kinds, []string{contract.NoticeSessions, contract.NoticeTasks}) {
		t.Fatalf("drained notices = %v (alive=%v), want [sessions tasks]", kinds, alive)
	}
}

// isSessionDelete distinguishes whole-Session DELETE from sub-resource DELETE,
// and GET RouteSession returns full LastRun/LastReply parity with listSessions.
func TestSessionDeleteMatchAndGetSessionLastReply(t *testing.T) {
	t.Parallel()
	if !isSessionDelete(httptest.NewRequest(http.MethodDelete, "/v1/sessions/s1", http.NoBody)) {
		t.Error("isSessionDelete rejected DELETE /v1/sessions/s1")
	}
	if isSessionDelete(httptest.NewRequest(http.MethodDelete, "/daemon/v1/sessions/s1/messages/m1", http.NoBody)) {
		t.Error("isSessionDelete matched message withdrawal DELETE")
	}
	if isSessionDelete(httptest.NewRequest(http.MethodGet, "/v1/sessions/s1", http.NoBody)) {
		t.Error("isSessionDelete matched GET")
	}

	r := newRig(t, testkit.NewFakeModel(testkit.Text("final reply text")), nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "hello"}, 1)

	var got contract.SessionInfo
	if code := r.do(http.MethodGet, path(contract.RouteSession, s.ID), nil, &got); code != http.StatusOK {
		t.Fatalf("GET session = %d, want 200", code)
	}
	if got.Last == nil || got.Last.Reply != "final reply text" || got.Last.Status != string(core.RunStatusCompleted) {
		t.Fatalf("GET session Last = %+v, want completed reply %q", got.Last, "final reply text")
	}
}

// endingRig serves a Session whose first Run has stored its run_ended, while
// the Harness still holds its admission until release is called. edit may
// change its Config.
func endingRig(t *testing.T, edit func(*testConfig)) (r *rig, id string, release func()) {
	t.Helper()
	ending, letGo := make(chan struct{}), make(chan struct{})
	ends := sync.OnceFunc(func() { close(ending) })
	release = sync.OnceFunc(func() { close(letGo) })
	r = newRig(t, testkit.NewFakeModel(testkit.Text("done"), testkit.Text("done again")), func(cfg *testConfig) {
		cfg.Admitter = funcAdmitter(func(context.Context, host.Admission, host.Load) (func(), error) {
			return func() {
				ends()
				<-letGo
			}, nil
		})
		if edit != nil {
			edit(cfg)
		}
	})
	// The rig closes only once its Runs are over, so the Run is let go before that.
	t.Cleanup(release)
	id = r.create(t.TempDir()).ID
	if status, code := r.prompt(id, contract.Prompt{Text: "go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	select {
	case <-ending:
	case <-time.After(waitFor):
		t.Fatal("timed out waiting for the Run to end")
	}
	return r, id, release
}

// serveDelete deletes the Session in the handler itself, under ctx, and sends
// the status once the handler returned.
func (r *rig) serveDelete(ctx context.Context, id string) <-chan int {
	status := make(chan int, 1)
	request := httptest.NewRequest(http.MethodDelete, path(contract.RuntimeRouteSession, id), http.NoBody).WithContext(ctx)
	go func() {
		answer := httptest.NewRecorder()
		r.h.Handler().ServeHTTP(answer, request)
		status <- answer.Code
	}()
	return status
}

// answersCanceled fails unless the handler of a canceled request returns with 408.
func answersCanceled(t *testing.T, status <-chan int) {
	t.Helper()
	select {
	case code := <-status:
		if code != http.StatusRequestTimeout {
			t.Fatalf("canceled delete = %d, want 408", code)
		}
	case <-time.After(waitFor):
		t.Fatal("timed out waiting for the canceled delete to return")
	}
}

// A Client that saw a Run end may delete the Session at once: the delete waits
// for what the Harness still releases, and is not refused as busy.
func TestDeleteWaitsForARunThatEnded(t *testing.T) {
	t.Parallel()
	r, id, release := endingRig(t, nil)
	var released atomic.Bool
	time.AfterFunc(20*time.Millisecond, func() {
		released.Store(true)
		release()
	})
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); code != http.StatusOK {
		t.Fatalf("delete right after the Run ended = %d, want 200", code)
	}
	if !released.Load() {
		t.Fatal("the delete was answered before the ended Run was released")
	}
	if code := r.do(http.MethodGet, path(contract.RouteSession, id), nil, nil); code != http.StatusNotFound {
		t.Fatalf("GET deleted session = %d, want 404", code)
	}
}

// Deleting a Session while a Run (or follow-on Run) is still active is refused
// as busy, and canceling a delete while it waits, for an ending Run or for the
// Session's lock, aborts it without deleting anything.
func TestDeleteRefusesActiveRunAndStopsOnCancel(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(*testing.T){
		"active run":                    deleteDuringARun,
		"follow-on run":                 deleteDuringAFollowOnRun,
		"canceled while waiting":        deleteCanceledWhileWaiting,
		"canceled while locked":         deleteCanceledWhileLocked,
		"canceled before it is refused": deleteCanceledDuringAReservation,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t)
		})
	}
}

func deleteDuringARun(t *testing.T) {
	t.Helper()
	g := newGates(answer("done"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hold"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "the model call", func() bool { return g.count() == 1 })
	var body errorBody
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, s.ID), nil, &body); code != http.StatusConflict || body.Code != string(models.CodeBusy) {
		t.Fatalf("delete during active Run = %d %+v, want 409 busy", code, body)
	}
	g.open(0)
	eventually(t, "run settled", func() bool { return !r.h.isRunning(s.ID) && !r.h.isAdmitted(s.ID) })
}

func deleteDuringAFollowOnRun(t *testing.T) {
	t.Helper()
	g := newGates(refuse(), answer("follow-done"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "first call", func() bool { return g.count() == 1 })
	if status, sent := r.send(s.ID, contract.MessageFollowUp, "f1"); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("follow-up = %d %+v", status, sent)
	}
	g.open(0)
	eventually(t, "follow-on call", func() bool { return g.count() == 2 })
	var body errorBody
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, s.ID), nil, &body); code != http.StatusConflict || body.Code != string(models.CodeBusy) {
		t.Fatalf("delete during follow-on Run = %d %+v, want 409 busy", code, body)
	}
	g.open(1)
	eventually(t, "follow-on settled", func() bool { return !r.h.isRunning(s.ID) && !r.h.isAdmitted(s.ID) })
}

func deleteCanceledWhileWaiting(t *testing.T) {
	t.Helper()
	r, id, release := endingRig(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	status := r.serveDelete(ctx, id)
	// The pause lets the delete reach its wait; one canceled sooner is answered the same.
	time.AfterFunc(20*time.Millisecond, cancel)
	answersCanceled(t, status)
	// One that comes canceled cannot read the Record to know that the Run ended.
	answersCanceled(t, r.serveDelete(ctx, id))
	release()
	eventually(t, "admission released", func() bool { return !r.h.isRunning(id) && !r.h.isAdmitted(id) })
	if code := r.do(http.MethodGet, path(contract.RouteSession, id), nil, nil); code != http.StatusOK {
		t.Fatalf("GET session after canceled delete = %d, want 200", code)
	}
}

func deleteCanceledWhileLocked(t *testing.T) {
	t.Helper()
	r := newRig(t, testkit.NewFakeModel(), nil)
	id := r.create(t.TempDir()).ID
	info, err := r.h.orch.sched.add(&scheduleEntry{
		ParentSession: id, Mode: contract.SpawnModeNotify, Kind: contract.ScheduleKindOnce, NextRunAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	stored := func() bool {
		_, ok := r.scheduled(info.ID)
		return ok
	}
	unlock := sync.OnceFunc(r.h.sessionLife.lock(id))
	t.Cleanup(unlock)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	status := r.serveDelete(ctx, id)
	eventually(t, "the delete to wait for the lock", func() bool {
		r.h.sessionLife.mu.Lock()
		defer r.h.sessionLife.mu.Unlock()
		return r.h.sessionLife.locks[id].refs == 2
	})
	cancel()
	unlock()
	answersCanceled(t, status)
	if code := r.do(http.MethodGet, path(contract.RouteSession, id), nil, nil); code != http.StatusOK || !stored() {
		t.Fatalf("after a canceled delete the Session = %d and its schedule is stored = %t, want 200 and true", code, stored())
	}
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); code != http.StatusOK || stored() {
		t.Fatalf("delete = %d and the schedule is stored = %t, want 200 and false", code, stored())
	}
}

func deleteCanceledDuringAReservation(t *testing.T) {
	t.Helper()
	r := newRig(t, testkit.NewFakeModel(), nil)
	id := r.create(t.TempDir()).ID
	if err := r.h.reserve(id); err != nil {
		t.Fatal(err)
	}
	defer r.h.unreserve(id)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	answersCanceled(t, r.serveDelete(ctx, id))
}
