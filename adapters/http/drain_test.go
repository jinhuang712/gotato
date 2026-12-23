package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

func TestReadyzReportsDraining(t *testing.T) {
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: memStore(),
	}, []profile.AgentProfile{{Name: "slow", Model: model}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)

	go func() { _, _ = runner.Run(context.Background(), host.RunRequest{Prompt: "hi"}) }()
	deadline := time.Now().Add(10 * time.Second)
	waitUntil(t, deadline, "the held Run did not reach the model", func() bool { return model.Calls() > 0 })
	drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() { _ = runner.Drain(drainCtx) }()
	waitUntil(t, deadline, "the Runner did not start draining", runner.Draining)
	status, body := call(t, server, http.MethodGet, "/readyz", nil)
	if status != http.StatusServiceUnavailable || !strings.Contains(string(body), `"draining":true`) {
		t.Fatalf("readyz while draining = %d %s", status, body)
	}
	close(block)
}

// drainGate answers once its gate opens, and reports each call as it starts.
type drainGate struct {
	gate    chan struct{}
	started chan struct{}
}

func (m *drainGate) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	m.started <- struct{}{}
	select {
	case <-m.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return testkit.NewFakeModel(testkit.Text("finished")).Stream(ctx, models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m *drainGate) Config() models.ModelConfig { return models.ModelConfig{} }

// startedModel reports each call of a hanging model as it starts.
type startedModel struct {
	hangingModel

	started chan struct{}
}

func (m startedModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.started <- struct{}{}
	return m.hangingModel.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m startedModel) Config() models.ModelConfig { return models.ModelConfig{} }

// openStream starts a streaming Run and reads its frames in the background.
func openStream(t *testing.T, server *httptest.Server, path, body string) <-chan []frame {
	t.Helper()
	response, err := http.Post(server.URL+path, "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan []frame, 1)
	go func() {
		defer func() { _ = response.Body.Close() }()
		out <- readAll(response.Body)
	}()
	return out
}

// TestDrainEndsStreamsInOrder: while an instance drains, /readyz answers 503
// and a new Run is refused; a Run that finishes in time ends its stream with
// its result, as always; and a Run the drain stops at its deadline ends its
// stream with its result and then a reconnect frame.
func TestDrainEndsStreamsInOrder(t *testing.T) {
	t.Parallel()
	gated := &drainGate{gate: make(chan struct{}), started: make(chan struct{}, 4)}
	openGate := sync.OnceFunc(func() { close(gated.gate) })
	t.Cleanup(openGate)
	hanging := startedModel{started: make(chan struct{}, 4)}
	store := memStore()
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: store,
	}, []profile.AgentProfile{{Name: "gated", Model: gated}, {Name: "hanging", Model: hanging}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	ctx := context.Background()
	finishing, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "gated"})
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "hanging"})
	if err != nil {
		t.Fatal(err)
	}
	finished := openStream(t, server, "/v1/sessions/"+finishing.ID+"/runs/stream", `{"prompt":"finish"}`)
	cut := openStream(t, server, "/v1/sessions/"+stopped.ID+"/runs/stream", `{"prompt":"wait"}`)
	<-gated.started
	<-hanging.started
	if status, body := call(t, server, http.MethodGet, "/readyz", nil); status != http.StatusOK {
		t.Fatalf("readyz before the drain = %d %s", status, body)
	}

	drainCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	drained := make(chan error, 1)
	go func() { drained <- runner.Drain(drainCtx) }()
	waitUntil(t, time.Now().Add(10*time.Second), "the Runner did not start draining", runner.Draining)
	if status, body := call(t, server, http.MethodGet, "/readyz", nil); status != http.StatusServiceUnavailable || !strings.Contains(string(body), `"draining":true`) {
		t.Fatalf("readyz while draining = %d %s", status, body)
	}
	assertNewRunRefusedWhileDraining(t, runner, server)

	openGate()
	assertEndsCompleted(t, <-finished)
	if err := <-drained; err == nil {
		t.Fatal("drain = nil, want its deadline")
	}
	assertEndsCanceledThenReconnect(t, <-cut)
	// By then its Session is released.
	loaded, err := store.Records.Load(ctx, stopped.ID)
	if err != nil || heldOf(loaded) {
		t.Fatalf("the stopped Run's Session = %+v, %v; want released", loaded.Header, err)
	}
}

// assertNewRunRefusedWhileDraining checks that a new Run is refused before the
// stream starts, with the status a run answers: 503 marked not run, so a load
// balancer sends it to another instance. Creating the Session still works while
// draining.
func assertNewRunRefusedWhileDraining(t *testing.T, runner *host.Runner, server *httptest.Server) {
	t.Helper()
	fresh, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "gated"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/sessions/" + fresh.ID + "/runs", "/v1/sessions/" + fresh.ID + "/runs/stream"} {
		resp, body := via(server).send(t, http.MethodPost, path, map[string]any{"prompt": "new"}, nil)
		if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get(httpapi.NotRunHeader) != "true" ||
			!strings.Contains(string(body), `"code":"draining"`) || !strings.Contains(string(body), `"not_run":true`) ||
			!strings.Contains(string(body), `"retryable":true`) {
			t.Fatalf("a new Run on %s while draining = %d %s (not run %q), want 503, draining, not run, retryable",
				path, resp.StatusCode, body, resp.Header.Get(httpapi.NotRunHeader))
		}
	}
}

// assertEndsCompleted checks the stream of a Run that finished in the drain.
func assertEndsCompleted(t *testing.T, frames []frame) {
	t.Helper()
	if last := frames[len(frames)-1]; last.event != "result" || !strings.Contains(last.data, `"status":"completed"`) || strings.Contains(last.data, "reconnect") {
		t.Fatalf("a Run that finished in the drain ends with %+v, want its completed result", last)
	}
}

// assertEndsCanceledThenReconnect checks the stream of a Run the drain stopped:
// its result, and then the frame that says when to reconnect.
func assertEndsCanceledThenReconnect(t *testing.T, frames []frame) {
	t.Helper()
	if len(frames) < 2 {
		t.Fatalf("a stopped Run's stream = %+v", frames)
	}
	result, reconnect := frames[len(frames)-2], frames[len(frames)-1]
	if result.event != "result" || !strings.Contains(result.data, `"status":"canceled"`) {
		t.Fatalf("a stopped Run's result = %+v, want canceled", result)
	}
	var hint host.Reconnect
	if reconnect.event != "reconnect" || json.Unmarshal([]byte(reconnect.data), &hint) != nil || hint.RetryAfterMS <= 0 || reconnect.retry == "" {
		t.Fatalf("a stopped Run's stream ends with %+v, want a reconnect frame with a delay", reconnect)
	}
	if reconnect.retry != strconv.FormatInt(hint.RetryAfterMS, 10) {
		t.Fatalf("retry %q and retry_after_ms in %s differ", reconnect.retry, reconnect.data)
	}
}
