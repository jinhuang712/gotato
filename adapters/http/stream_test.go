package http_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A refusal that happens before the Run holds its Session answers on the
// streaming route as it does on the run route: the same status, the same
// headers, and no stream. The stream starts once the Run is really starting.
func TestRunStreamAnswersRefusalsAsRunDoes(t *testing.T) {
	t.Parallel()
	same := func(t *testing.T, in *instance, id string, wantStatus int) {
		t.Helper()
		var want *http.Response
		var wantBody []byte
		for _, route := range []string{"/runs", "/runs/stream"} {
			resp, data := in.post(t, "/v1/sessions/"+id+route, map[string]any{"prompt": "again"})
			if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
				t.Fatalf("%s started a stream: %d %s", route, resp.StatusCode, data)
			}
			if resp.StatusCode != wantStatus {
				t.Fatalf("%s = %d %s, want %d", route, resp.StatusCode, data, wantStatus)
			}
			if want == nil {
				want, wantBody = resp, data
				continue
			}
			for _, header := range []string{httpapi.NotRunHeader, "Retry-After"} {
				if got := resp.Header.Get(header); got != want.Header.Get(header) {
					t.Fatalf("%s: header %s = %q, the run route sent %q", route, header, got, want.Header.Get(header))
				}
			}
			if !bytes.Equal(data, wantBody) {
				t.Fatalf("%s body = %s, the run route sent %s", route, data, wantBody)
			}
		}
		if want.Header.Get(httpapi.NotRunHeader) != "true" {
			t.Fatal("the refusal is not marked not run")
		}
	}

	t.Run("busy here", func(t *testing.T) {
		t.Parallel()
		g := newGate()
		in := newInstance(t, testkit.MemStore(), "a", g)
		id, wait := running(t, in, g)
		same(t, in, id, http.StatusConflict)
		close(g.release)
		wait()
	})
	t.Run("held on another instance", func(t *testing.T) {
		t.Parallel()
		g := newGate()
		store := testkit.MemStore()
		a := newInstance(t, store, "a", g)
		b := newInstance(t, store, "b", testkit.NewFakeModel(testkit.Text("x")))
		id, wait := running(t, a, g)
		same(t, b, id, http.StatusConflict)
		close(g.release)
		wait()
	})
	t.Run("missing session", func(t *testing.T) {
		in := newInstance(t, testkit.MemStore(), "a", testkit.NewFakeModel(testkit.Text("x")))
		same(t, in, "nope", http.StatusNotFound)
	})
	t.Run("unknown agent", func(t *testing.T) {
		store := testkit.MemStore()
		a := newInstance(t, store, "a", testkit.NewFakeModel(testkit.Text("x")))
		s, err := a.runner.CreateSession(t.Context(), host.CreateSessionRequest{Agent: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		// A deploy that dropped the Agent: a second Instance that lacks it.
		other, err := host.New(workload.WithAgents(host.Config{Store: store}, []profile.AgentProfile{{Name: "else", Model: testkit.NewFakeModel(testkit.Text("x"))}}...))
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(httpapi.New(other))
		t.Cleanup(func() { server.Close(); _ = other.Close(t.Context()) })
		same(t, &instance{server: server, runner: other}, s.ID, http.StatusBadRequest)
	})
}

func TestStreamRunSSE(t *testing.T) {
	server, _ := newServer(t)
	id := newSession(t, server, "demo")
	data, _ := json.Marshal(map[string]any{"prompt": "use-tool"})
	resp, err := http.Post(server.URL+"/v1/sessions/"+id+"/runs/stream", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %s", ct)
	}
	var events []string
	var resultData string
	for _, next := range readAll(resp.Body) {
		if next.event == "" {
			continue
		}
		events = append(events, next.event)
		if next.event == "result" {
			resultData = next.data
		}
	}
	// A Run streams the Session's stored Events, from the claim that starts it
	// to run_ended, and then its result. The store's timings
	// are Instance Events: they are not in it.
	if len(events) < 5 || events[0] != "session_claimed" || !slices.Contains(events, "run_started") ||
		events[len(events)-2] != "run_ended" || events[len(events)-1] != "result" {
		t.Fatalf("events = %v", events)
	}
	if slices.Contains(events, "session_saved") || slices.Contains(events, "session_loaded") {
		t.Fatalf("a Run's stream carries Instance Events: %v", events)
	}
	var result host.RunResponse
	if err := json.Unmarshal([]byte(resultData), &result); err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %s err=%v", resultData, err)
	}
	if !slices.Contains(events, "context_built") {
		t.Fatalf("context_built not streamed: %v", events)
	}
}
