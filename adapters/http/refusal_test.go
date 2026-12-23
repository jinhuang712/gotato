package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// gatedModel holds its reply until its gate opens.
type gatedModel struct {
	gate, started chan struct{}
}

func (m gatedModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	close(m.started)
	select {
	case <-m.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return hangingModel{}.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m gatedModel) Config() models.ModelConfig { return models.ModelConfig{} }

// A Run on a Session that runs on another instance waits, then answers 409
// with Retry-After.
func TestBusyOnAnotherInstanceAnswers409WithRetryAfter(t *testing.T) {
	store := memStore()
	held := gatedModel{gate: make(chan struct{}), started: make(chan struct{})}
	holder, err := host.New(workload.WithAgents(host.Config{Store: store, Instance: "instance-a"}, []profile.AgentProfile{{Name: "slow", Model: held}}...))
	if err != nil {
		t.Fatal(err)
	}
	other, err := host.New(workload.WithAgents(
		host.Config{Store: store, Instance: "instance-b", Heartbeat: host.Heartbeat{Wait: 100 * time.Millisecond}},
		[]profile.AgentProfile{{Name: "slow", Model: hangingModel{}}}...,
	))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		close(held.gate)
		_ = holder.Close(context.Background())
		_ = other.Close(context.Background())
	})
	ctx := context.Background()
	s, err := holder.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, _ = holder.Run(runCtx, host.RunRequest{SessionID: s.ID, Prompt: "slow"})
	}()
	<-held.started

	server := httptest.NewServer(httpapi.New(other))
	t.Cleanup(server.Close)
	response, err := http.Post(server.URL+"/v1/sessions/"+s.ID+"/runs", "application/json", strings.NewReader(`{"prompt":"meanwhile"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusConflict || response.Header.Get("Retry-After") == "" {
		t.Fatalf("status = %d, Retry-After = %q; want 409 with Retry-After", response.StatusCode, response.Header.Get("Retry-After"))
	}
}

// A Run refused at capacity is known before any byte is written, so the
// streaming routes answer it as the run route does, 429, and not with a 200 and an
// error in the stream. The refusal is marked not run, as the runtime says: no
// Run started, so another instance may take it.
func TestStreamingRoutesAnswerCapacityBeforeTheStream(t *testing.T) {
	gate := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("done"))
	model.Block = gate
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: memStore(),

		Admitter: host.Limits{MaxActiveRuns: 1},
	}, []profile.AgentProfile{{Name: "gated", Model: model}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	held := make(chan struct{})
	go func() {
		defer close(held)
		_, _ = runner.Run(context.Background(), host.RunRequest{Prompt: "hold"})
	}()
	t.Cleanup(func() { close(gate); <-held })
	waitUntil(t, time.Now().Add(10*time.Second), "the held Run did not reach the model", func() bool { return model.Calls() > 0 })
	fresh, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "gated"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/sessions/" + fresh.ID + "/runs", "/v1/sessions/" + fresh.ID + "/runs/stream"} {
		resp, data := via(server).send(t, http.MethodPost, path, map[string]any{"prompt": "new"}, nil)
		if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get(httpapi.NotRunHeader) != "true" {
			t.Fatalf("%s at capacity = %d %s, mark %q; want 429, marked not run", path, resp.StatusCode, data, resp.Header.Get(httpapi.NotRunHeader))
		}
		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("%s started a stream", path)
		}
	}
}

// fullServer returns a server whose Runner holds one Session in a held Run and
// refuses to activate a second.
func fullServer(t *testing.T) (*httptest.Server, *host.Runner) {
	t.Helper()
	gate := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("done"))
	model.Block = gate
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: memStore(),

		Bounds: host.Bounds{MaxActiveSessions: 1},
	}, []profile.AgentProfile{{Name: "gated", Model: model}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	held := make(chan struct{})
	go func() {
		defer close(held)
		_, _ = runner.Run(context.Background(), host.RunRequest{Prompt: "hold"})
	}()
	t.Cleanup(func() { close(gate); <-held })
	waitUntil(t, time.Now().Add(5*time.Second), "the held Run did not reach the model", func() bool { return model.Calls() > 0 })
	return server, runner
}

// A full instance answers 503 and marks it "not run", in a header and in the
// body, so a load balancer retries it on another instance without running it
// twice. It is told apart from the other 503, a store failure, which may have
// run.
func TestActivationLimitAnswers503MarkedNotRun(t *testing.T) {
	server, runner := fullServer(t)
	before, _ := runner.Sessions(context.Background(), store.ListQuery{})

	// A stored idle Session is refused; nothing is activated.
	idle, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "gated"})
	if err != nil {
		t.Fatal(err)
	}
	resp, data := via(server).send(t, http.MethodPost, "/v1/sessions/"+idle.ID+"/runs", map[string]any{"prompt": "wake"}, map[string]string{"session-id": idle.ID})
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get(httpapi.NotRunHeader) != "true" {
		t.Fatalf("an idle Session on a full instance = %d, header %q: %s", resp.StatusCode, resp.Header.Get(httpapi.NotRunHeader), data)
	}
	var body struct {
		Code   string `json:"code"`
		NotRun bool   `json:"not_run"`
	}
	if err := json.Unmarshal(data, &body); err != nil || body.Code != "overloaded" || !body.NotRun {
		t.Fatalf("body = %s", data)
	}
	after, _ := runner.Sessions(context.Background(), store.ListQuery{})
	if len(after.Infos) != len(before.Infos)+1 {
		t.Fatalf("Sessions before %d, after %d: the refusals created one", len(before.Infos), len(after.Infos))
	}

	// A streaming request is refused before the stream starts, with the same
	// 503 and mark, so a load balancer can retry it on another instance.
	for _, path := range []string{"/v1/sessions/" + idle.ID + "/runs/stream"} {
		resp, data = via(server).send(t, http.MethodPost, path, map[string]any{"prompt": "new"}, nil)
		if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get(httpapi.NotRunHeader) != "true" || !strings.Contains(string(data), `"not_run":true`) {
			t.Fatalf("a streamed refusal on %s = %d %s, header %q", path, resp.StatusCode, data, resp.Header.Get(httpapi.NotRunHeader))
		}
		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("%s started a stream", path)
		}
	}

	// Other 503s are not marked: a refusal for any other reason keeps it off.
	resp, _ = via(server).send(t, http.MethodGet, "/readyz", nil, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get(httpapi.NotRunHeader) != "" {
		t.Fatalf("readyz on a full instance = %d, mark %q; a full instance stays ready for the Sessions it holds", resp.StatusCode, resp.Header.Get(httpapi.NotRunHeader))
	}
}

// /readyz reports a drain with 503, and reports how many Sessions the
// instance has active, so an operator sees how close it is to its limit.
func TestReadyzReportsActiveSessions(t *testing.T) {
	server, _ := fullServer(t)
	resp, data := via(server).send(t, http.MethodGet, "/readyz", nil, nil)
	var body struct {
		OK             bool `json:"ok"`
		ActiveRuns     int  `json:"active_runs"`
		ActiveSessions int  `json:"active_sessions"`
	}
	if err := json.Unmarshal(data, &body); err != nil || resp.StatusCode != http.StatusOK || !body.OK || body.ActiveRuns != 1 || body.ActiveSessions != 1 {
		t.Fatalf("readyz = %d %s", resp.StatusCode, data)
	}
}
