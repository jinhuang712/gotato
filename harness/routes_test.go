package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Status, Catalog and the task routes answer from the Config.
func TestStatusCatalogAndTasks(t *testing.T) {
	t.Parallel()
	tasks := &fakeTasks{}
	wrong := contract.Problem{Path: "/home/a file", Why: "is wrong"}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) {
		cfg.Tasks = tasks
		cfg.Socket = "/run/x.sock"
		cfg.Registry = registry.New(registry.Config{})
		cfg.Problems = func() []contract.Problem { return []contract.Problem{wrong} }
	})
	var status contract.Status
	if code := r.do(http.MethodGet, contract.RouteStatus, nil, &status); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if status.PID != os.Getpid() || status.Version != "test" || status.Socket != "/run/x.sock" || status.Draining {
		t.Errorf("status = %+v", status)
	}
	var catalog contract.Catalog
	workspace := t.TempDir()
	writeFile(t, workspace, "AGENTS.md", "Answer briefly.")
	r.do(http.MethodGet, contract.RouteCatalog+"?workspace="+url.QueryEscape(workspace), nil, &catalog)
	if !catalog.KeySet || len(catalog.Models) == 0 || len(catalog.Providers) == 0 ||
		catalog.Workspace != workspace || len(catalog.Rules) != 1 || !slices.Equal(catalog.Problems, []contract.Problem{wrong}) || catalog.DefaultModel == "" {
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
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	events, err := r.h.Runner().Events(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e core.Event) bool { _, ok := e.(core.ToolResultSpilled); return ok }) {
		t.Error("no tool_result_spilled in the Record")
	}
	// The harness and the window cut the line for the model off by its mark.
	if last := model.Requests()[1].Messages; !strings.Contains(models.TextOf(last[len(last)-1]), "\n"+contract.SpillMark) {
		t.Errorf("the kept part ends with no line that starts with %q", contract.SpillMark)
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
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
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
		if code := r.do(tc.method, tc.route, nil, &body); code != http.StatusNotFound || body.Code != contract.CodeNoRoute {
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
	return body.Code != contract.CodeNoRoute
}

// decodeUpTo returns 413 on oversized bodies and 400 on trailing JSON tokens,
// WriteError emits Retry-After when retry_after_ms is present, Handler() is
// cached, and hub coalesces distinct notice kinds without dropping any.
func TestStrictDecodeRetryAfterCachedHandlerAndHubCoalescing(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	served, again := r.h.Handler(), r.h.Handler()
	if served != again {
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
	big := `{"workspace":"` + strings.Repeat("x", contract.MaxBodyBytes+10) + `"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, contract.RouteSessions, strings.NewReader(big))
	r.h.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), string(codeBodyTooLarge)) {
		t.Fatalf("oversized JSON = %d %s, want 413 body_too_large", rec.Code, rec.Body.String())
	}

	// Retry-After header emitted from retry_after_ms detail.
	rec = httptest.NewRecorder()
	WriteError(rec, &models.RuntimeError{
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

// The body of a request that may go without one is optional and bounded, as that
// of any other.
func TestTheApprovalOfAProposalReadsItsBodyAsEveryRoute(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), func(c *testConfig) { c.Proposals = proposals.New("", t.TempDir()) })
	for _, c := range []struct {
		what, body string
		status     int
		code       string
	}{
		{"no body", "", http.StatusNotFound, string(models.CodeNotFound)},
		{"a body that is no JSON", "{", http.StatusBadRequest, string(models.CodeInvalidArgument)},
		{"a body past the bound", `{"body":"` + strings.Repeat("a", contract.MaxBodyBytes) + `"}`, http.StatusRequestEntityTooLarge, string(codeBodyTooLarge)},
	} {
		answer, err := r.server.Client().Post(r.server.URL+path(contract.RouteRuleProposalApprove, "p1"), "application/json", strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		var body errorBody
		err = json.NewDecoder(answer.Body).Decode(&body)
		_ = answer.Body.Close()
		if err != nil || answer.StatusCode != c.status || body.Code != c.code {
			t.Errorf("%s: %d %+v (%v), want %d %s", c.what, answer.StatusCode, body, err, c.status, c.code)
		}
	}
}

// The refusal of a task that is not there says so once.
func TestTheRefusalOfAnUnknownTaskSaysSoOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	answer, err := r.server.Client().Post(r.server.URL+path(contract.RouteStopTask, "nope"), "application/json", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	var body errorBody
	if err := json.NewDecoder(answer.Body).Decode(&body); err != nil || body.Message != errNoTask.Message {
		t.Errorf("the refusal says %q (%v), want %q", body.Message, err, errNoTask.Message)
	}
}

// A task that does not end is not said to be unknown.
func TestATaskThatCannotBeStoppedIsNotUnknown(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), func(c *testConfig) {
		c.Tasks = &fakeTasks{stop: func() error { return errors.New("a process of t1 does not end") }}
	})
	if code := r.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, nil); code != http.StatusInternalServerError {
		t.Errorf("stop of a task that does not end = %d, want 500", code)
	}
}
