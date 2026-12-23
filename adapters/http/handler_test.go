package http_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestSessionLifecycleOverHTTP(t *testing.T) {
	server, _ := newServer(t)
	summary := createsASession(t, server)
	runsAPrompt(t, server, summary.ID)
	filtersItsEvents(t, server, summary.ID)
	showsItsContextAndCompacts(t, server, summary.ID)
	fork := forks(t, server, summary)
	listsAndDeletes(t, server, fork.ID)
}

// createdSession is the answer to a request that makes a Session.
type createdSession struct {
	record.Info

	RecordEpoch string `json:"record_epoch"`
}

func createsASession(t *testing.T, server *httptest.Server) createdSession {
	t.Helper()
	status, body := call(t, server, http.MethodPost, "/v1/sessions", map[string]any{"agent": "demo", "metadata": map[string]string{"tenant": "x"}})
	if status != http.StatusCreated {
		t.Fatalf("create = %d %s", status, body)
	}
	var summary createdSession
	_ = json.Unmarshal(body, &summary)
	if summary.RecordEpoch == "" {
		t.Fatalf("the create answer has no record_epoch: %s", body)
	}
	if summary.ID == "" || summary.Metadata["gotato.agent"] != "demo" || summary.Metadata["tenant"] != "x" {
		t.Fatalf("summary = %+v", summary)
	}
	return summary
}

// runsAPrompt runs a prompt that calls a Tool, and reads the Session back.
func runsAPrompt(t *testing.T, server *httptest.Server, id string) {
	t.Helper()
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/runs", map[string]any{"prompt": "use-tool"})
	if status != http.StatusOK {
		t.Fatalf("run = %d %s", status, body)
	}
	var result host.RunResponse
	_ = json.Unmarshal(body, &result)
	if result.Result.Status != core.RunStatusCompleted || result.Result.Metrics.ToolCalls != 1 || result.Messages != 4 {
		t.Fatalf("result = %+v", result)
	}

	status, body = call(t, server, http.MethodGet, "/v1/sessions/"+id, nil)
	var doc record.Document
	_ = json.Unmarshal(body, &doc)
	if status != http.StatusOK || len(doc.Messages) != 4 || len(doc.Runs) != 1 {
		t.Fatalf("get = %d messages=%d runs=%d", status, len(doc.Messages), len(doc.Runs))
	}
}

func filtersItsEvents(t *testing.T, server *httptest.Server, id string) {
	t.Helper()
	status, body := call(t, server, http.MethodGet, "/v1/sessions/"+id+"/events?kind=context_built", nil)
	if status != http.StatusOK {
		t.Fatalf("events = %d %q", status, body)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		t.Fatalf("no events returned: %q", body)
	}
	lines := strings.SplitSeq(trimmed, "\n")
	for line := range lines {
		filtered, err := core.UnmarshalEvent([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		if filtered.Kind() != core.EventKindContextBuilt {
			t.Fatalf("event kind = %q, want context_built", filtered.Kind())
		}
	}
}

func showsItsContextAndCompacts(t *testing.T, server *httptest.Server, id string) {
	t.Helper()
	status, body := call(t, server, http.MethodGet, "/v1/sessions/"+id+"/context", nil)
	var report map[string]any
	_ = json.Unmarshal(body, &report)
	if status != http.StatusOK || report["prefix_hash"] == "" || report["selected_messages"] != float64(4) {
		t.Fatalf("context = %d %v", status, report)
	}

	for _, prompt := range []string{"a", "b"} {
		call(t, server, http.MethodPost, "/v1/sessions/"+id+"/runs", map[string]any{"prompt": prompt})
	}
	status, body = call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", map[string]any{"keep_messages": 2})
	var compact map[string]any
	_ = json.Unmarshal(body, &compact)
	if status != http.StatusOK || compact["replaced"] != true || compact["messages_after"] != float64(6) {
		t.Fatalf("compact = %d %v", status, compact)
	}
}

// forks forks the Session of summary, which holds 6 Messages by now.
func forks(t *testing.T, server *httptest.Server, summary createdSession) createdSession {
	t.Helper()
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+summary.ID+"/fork", nil)
	var fork createdSession
	_ = json.Unmarshal(body, &fork)
	if status != http.StatusCreated || fork.ParentID != summary.ID || fork.Messages != 6 || fork.RecordEpoch == "" || fork.RecordEpoch == summary.RecordEpoch {
		t.Fatalf("fork = %d %+v", status, fork)
	}
	return fork
}

// listsAndDeletes lists the Session and its fork, and deletes the fork.
func listsAndDeletes(t *testing.T, server *httptest.Server, fork string) {
	t.Helper()
	status, body := call(t, server, http.MethodGet, "/v1/sessions", nil)
	var list store.ListPage
	_ = json.Unmarshal(body, &list)
	if status != http.StatusOK || len(list.Infos) != 2 || list.Next != "" {
		t.Fatalf("list = %d %s", status, body)
	}

	status, _ = call(t, server, http.MethodDelete, "/v1/sessions/"+fork, nil)
	if status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	status, body = call(t, server, http.MethodGet, "/v1/sessions/"+fork, nil)
	if status != http.StatusNotFound || !strings.Contains(string(body), "not found") {
		t.Fatalf("get deleted = %d %s", status, body)
	}
}

func TestRunAndErrors(t *testing.T) {
	server, _ := newServer(t)
	id := newSession(t, server, "echo")
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/runs", map[string]any{"prompt": "hi"})
	var result host.RunResponse
	_ = json.Unmarshal(body, &result)
	if status != http.StatusOK || result.FinalText != "echo: hi" || result.SessionID != id || result.Agent != "echo" {
		t.Fatalf("run = %d %+v", status, result)
	}
	cases := []struct {
		method, path string
		body         any
		status       int
		code         string
	}{
		{http.MethodPost, "/v1/sessions/" + id + "/runs", map[string]any{}, http.StatusBadRequest, ""},
		{http.MethodPost, "/v1/sessions", map[string]any{"agent": "nope"}, http.StatusBadRequest, "invalid_argument"},
		{http.MethodPost, "/v1/sessions/" + id + "/runs", map[string]any{"prompt": "x", "continue": true}, http.StatusBadRequest, "invalid_argument"},
		{http.MethodPost, "/v1/sessions/" + id + "/runs", map[string]any{"prompt": "x", "bogus": 1}, http.StatusBadRequest, ""},
		{http.MethodPost, "/v1/sessions/" + id + "/runs", map[string]any{"prompt": "x", "agent": "nope"}, http.StatusBadRequest, "invalid_argument"},
		{http.MethodPost, "/v1/sessions/missing/runs", map[string]any{"prompt": "x"}, http.StatusNotFound, ""},
		{http.MethodPost, "/v1/sessions/missing/abort", nil, http.StatusNotFound, "not_found"},
		{http.MethodGet, "/v1/sessions/missing/context", nil, http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		status, body := call(t, server, tc.method, tc.path, tc.body)
		if status != tc.status {
			t.Errorf("%s %s = %d, want %d (%s)", tc.method, tc.path, status, tc.status, body)
		}
		if tc.code != "" && !strings.Contains(string(body), `"code":"`+tc.code+`"`) {
			t.Errorf("%s %s body = %s, want code %s", tc.method, tc.path, body, tc.code)
		}
	}
}

func TestExplicitSessionCreateIsExclusiveAndBodyIsBounded(t *testing.T) {
	server, _ := newServer(t)

	status, _ := call(t, server, http.MethodPost, "/v1/sessions", map[string]any{"id": "fixed"})
	if status != http.StatusCreated {
		t.Fatalf("create = %d", status)
	}
	status, body := call(t, server, http.MethodPost, "/v1/sessions", map[string]any{"id": "fixed"})
	if status != http.StatusConflict || !strings.Contains(string(body), "already exists") {
		t.Fatalf("duplicate create = %d %s", status, body)
	}

	// An oversized body is rejected with 413 rather than buffered.
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/sessions", strings.NewReader(`{"agent":"echo"}`+strings.Repeat(" ", 2<<20)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d", resp.StatusCode)
	}
}

func TestHealthAndAgents(t *testing.T) {
	server, _ := newServer(t)
	status, body := call(t, server, http.MethodGet, "/healthz", nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"contract":"2"`) {
		t.Fatalf("healthz = %d %s", status, body)
	}
	status, body = call(t, server, http.MethodGet, "/v1/agents", nil)
	if status != http.StatusOK || !strings.Contains(string(body), `["demo","echo"]`) || !strings.Contains(string(body), `"max_effect":{}`) {
		t.Fatalf("agents = %d %s", status, body)
	}
}

func TestAgentsReportMaxEffect(t *testing.T) {
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: memStore(),
	}, []profile.AgentProfile{
		{Name: "open", Model: testkit.EchoModel{}},
		{Name: "reader", Model: testkit.EchoModel{}, MaxEffect: models.ToolEffectRead},
	}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	status, body := call(t, server, http.MethodGet, "/v1/agents", nil)
	var out struct {
		Agents    []string          `json:"agents"`
		MaxEffect map[string]string `json:"max_effect"`
	}
	if err := json.Unmarshal(body, &out); err != nil || status != http.StatusOK {
		t.Fatalf("agents = %d %s (%v)", status, body, err)
	}
	if len(out.Agents) != 2 || len(out.MaxEffect) != 1 || out.MaxEffect["reader"] != "read" {
		t.Fatalf("agents = %s, want only reader capped at read", body)
	}
}

func TestRunTimeoutOutOfRangeIsRejected(t *testing.T) {
	server, _ := newServer(t)
	id := newSession(t, server, "echo")
	for _, timeout := range []int64{1 << 62, -1} {
		status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/runs", map[string]any{"prompt": "hi", "timeout_ms": timeout})
		if status != http.StatusBadRequest {
			t.Fatalf("timeout_ms=%d status = %d (%s), want 400", timeout, status, body)
		}
	}
}

// A JSON body is one value: data after it is refused, and the request does not
// run. A chunked body, which has no length to check first, is bound the same.
func TestABodyWithTrailingDataIsRefused(t *testing.T) {
	runner, err := host.New(workload.WithAgents(host.Config{Store: memStore()}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = runner.Close(context.Background()) }()
	rec, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	handler := httpapi.New(runner, httpapi.WithMaxBody(256))
	for name, tc := range map[string]struct {
		body   string
		chunks bool
		want   int
	}{
		"a second object":                 {body: `{"prompt":"hello"}{"prompt":"again"}`, want: http.StatusBadRequest},
		"garbage":                         {body: `{"prompt":"hello"} nonsense`, want: http.StatusBadRequest},
		"white space":                     {body: "{\"prompt\":\"hello\"}\n  \n", want: http.StatusOK},
		"trailing data in a chunked body": {body: `{"prompt":"hello"}{}`, chunks: true, want: http.StatusBadRequest},
		"a chunked tail past the limit":   {body: `{"prompt":"hello"}` + strings.Repeat(" ", 512) + `x`, chunks: true, want: http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(tc.body)
			if tc.chunks {
				body = io.MultiReader(strings.NewReader(tc.body)) // hides the length: ContentLength is -1
			}
			request := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+rec.ID+"/runs", body)
			request.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, request)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}
