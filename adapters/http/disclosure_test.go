package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

// failingSaveStore fails the write that ends a Run, with a store-internal
// message.
type failingSaveStore struct {
	testkit.StoreParts

	mu    sync.Mutex
	saves int
	// failFinal fails the write that ends a Run: the one holding run_ended.
	failFinal bool
}

func (s *failingSaveStore) fail(entries []record.Entry) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves++
	for _, entry := range entries {
		if s.failFinal && entry.Kind == core.EventKindRunEnded {
			return true
		}
	}
	return false
}

func (s *failingSaveStore) Create(ctx context.Context, id string, entries []record.Entry, summary record.Header) error {
	if s.fail(entries) {
		return errors.New("store: disk full at /var/secret/path")
	}
	return s.StoreParts.Create(ctx, id, entries, summary)
}

func (s *failingSaveStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	if s.fail(entries) {
		return errors.New("store: disk full at /var/secret/path")
	}
	return s.StoreParts.Append(ctx, id, after, entries, summary)
}

func TestInternalErrorsDoNotLeakStoreDetails(t *testing.T) {
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: testkit.AsStore(&failingSaveStore{StoreParts: testkit.PartsOf(testkit.MemStore()), failFinal: true}),
	}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)

	id := newSession(t, server, "echo")
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/runs", map[string]any{"prompt": "hi"})
	if status != http.StatusInternalServerError {
		t.Fatalf("status = %d (%s), want 500", status, body)
	}
	if strings.Contains(string(body), "disk full") || strings.Contains(string(body), "/var/secret/path") {
		t.Fatalf("response leaked store internals: %s", body)
	}
	if !strings.Contains(string(body), "Internal Server Error") {
		t.Fatalf("body = %s, want a stable message", body)
	}
}

type overflowingModel struct{}

func (overflowingModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return nil, overflowError{}
}

// Config states nothing: no window, no retention, no sampling.
func (overflowingModel) Config() models.ModelConfig { return models.ModelConfig{} }

type overflowError struct{}

func (overflowError) Error() string         { return "prompt is too long" }
func (overflowError) ContextOverflow() bool { return true }

func TestContextOverflowRunReportsItsCodeAndMapsTo422(t *testing.T) {
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: testkit.MemStore(),
	}, []profile.AgentProfile{{Name: "big", Model: overflowingModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)

	id := newSession(t, server, "big")
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/runs", map[string]any{"prompt": "hi"})
	// A Run that fails is a finished Run: 200, with the failure in the result.
	var out struct {
		Result struct {
			Status string `json:"status"`
			Error  struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("body = %s: %v", body, err)
	}
	// The Model's text stays on the Cause; the Message is fixed.
	failure := out.Result.Error
	if status != http.StatusOK || out.Result.Status != "failed" || failure.Code != "context_overflow" ||
		strings.Contains(failure.Message, "prompt is too long") || failure.Message == "" {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	// The same error, returned as a call's error, is 422.
	if got := httpapi.StatusFor(models.ErrorOf(models.CodeContextOverflow, "prompt is too long")); got != http.StatusUnprocessableEntity {
		t.Fatalf("StatusFor(context_overflow) = %d, want 422", got)
	}
}

const panicSentinel = "password=panic-sentinel"

type panickingStopper struct{}

func (panickingStopper) Stop(context.Context, core.TurnSnapshot) (core.StopDecision, error) {
	panic(panicSentinel)
}

// What an Extension panicked with does not reach the client of a Run.
func TestExtensionPanicTextDoesNotReachTheClient(t *testing.T) {
	r, err := host.New(workload.WithAgents(host.Config{Store: testkit.MemStore()}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}, Extensions: []any{panickingStopper{}}}}...))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(context.Background()) }()
	s, err := r.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	httpapi.New(r).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/sessions/"+s.ID+"/runs", strings.NewReader(`{"prompt":"hello"}`)))
	if !strings.Contains(w.Body.String(), "extension_failure") {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), panicSentinel) {
		t.Fatalf("the panic text reached the client: %s", w.Body.String())
	}
}
