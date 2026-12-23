package http_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// hangingModel streams nothing until its call ends, as a slow provider does.
type hangingModel struct{}

func (hangingModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return hangingStream{}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (hangingModel) Config() models.ModelConfig { return models.ModelConfig{} }

type hangingStream struct{}

func (hangingStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	<-ctx.Done()
	return models.ModelEvent{}, ctx.Err()
}

func (hangingStream) Close() error { return nil }

// A client that disconnects mid-stream still gets its Run settled and saved
// (GOALS.md O7).
func TestStreamDisconnectSettlesAndSavesTheRun(t *testing.T) {
	runner, err := host.New(workload.WithAgents(host.Config{Store: memStore()}, []profile.AgentProfile{{Name: "slow", Model: hangingModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})
	if err != nil {
		t.Fatal(err)
	}

	clientCtx, disconnect := context.WithCancel(ctx)
	defer disconnect()
	request, err := http.NewRequestWithContext(clientCtx, http.MethodPost, server.URL+"/v1/sessions/"+s.ID+"/runs/stream", bytes.NewReader([]byte(`{"prompt":"hello?"}`)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(response.Body)
	for lines.Scan() {
		if strings.TrimSpace(lines.Text()) == "event: context_built" {
			break
		}
	}
	disconnect()
	_ = response.Body.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		view, err := runner.Record(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		runs := view.Runs
		if len(runs) == 1 && runs[0].Status != core.RunStatusRunning && runner.ActiveRuns() == 0 {
			if runs[0].Status != core.RunStatusCanceled {
				t.Fatalf("run = %+v, want canceled", runs[0])
			}
			if messages := view.Messages; len(messages) != 1 || models.TextOf(messages[0]) != "hello?" {
				t.Fatalf("messages = %+v, want the prompt kept", messages)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the Run did not settle and save after the client left: runs %+v, active %d", runs, runner.ActiveRuns())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stalledWriter is a ResponseWriter whose client has stopped reading: its
// first Write blocks until the gate opens, as a full socket would.
type stalledWriter struct {
	header http.Header
	gate   chan struct{}
	mu     sync.Mutex
	body   strings.Builder
}

func (w *stalledWriter) Header() http.Header { return w.header }
func (w *stalledWriter) WriteHeader(int)     {}
func (w *stalledWriter) Flush()              {}

func (w *stalledWriter) Write(p []byte) (int, error) {
	<-w.gate
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.Write(p)
}

func (w *stalledWriter) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.String()
}

func endedIn(events []core.Event) bool {
	return slices.ContainsFunc(events, func(event core.Event) bool { return event.Kind() == core.EventKindRunEnded })
}

// An SSE client that stopped reading does not slow the Run: the Run completes
// and its Record holds every Event while the handler is stuck writing the
// first one; and when the client reads again it receives every stored Event
// once, in order.
func TestSSEClientThatStopsReadingDoesNotSlowTheRun(t *testing.T) {
	const calls = 400
	runner, s := bulkRunSession(t, calls)

	w := &stalledWriter{header: http.Header{}, gate: make(chan struct{})}
	request := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+s.ID+"/runs/stream", strings.NewReader(`{"prompt":"go"}`))
	request.Header.Set("Content-Type", "application/json")
	served := make(chan struct{})
	go func() {
		defer close(served)
		httpapi.New(runner).ServeHTTP(w, request)
	}()

	// The Run completes, and every Event is in the Record, with the handler
	// blocked on its first write.
	stored := settledEvents(t, runner, s.ID, w)
	select {
	case <-served:
		t.Fatal("the handler returned while its client was not reading")
	default:
	}
	counts := map[core.EventKind]int{}
	for _, event := range stored {
		counts[event.Kind()]++
	}
	if counts[core.EventKindToolStarted] != calls || counts[core.EventKindToolEnded] != calls || counts[core.EventKindToolResultCommitted] != calls {
		t.Fatalf("the Record is incomplete: %v", counts)
	}

	// The client reads again: it still gets every stored Event, once, in order.
	close(w.gate)
	select {
	case <-served:
	case <-time.After(30 * time.Second):
		t.Fatal("the handler did not finish after the client went on")
	}
	got, last := storedFramesOf(t, w.text())
	if last != "result" {
		t.Fatalf("the stream ended with %q, want result", last)
	}
	// The stream starts at the Run's first Event; the Record's from there on
	// is what it must equal.
	var first uint64
	if len(got) > 0 {
		_, _ = fmt.Sscanf(got[0][strings.Index(got[0], "#")+1:], "%d", &first)
	}
	var want []string
	for _, event := range stored {
		if event.Head().Number >= first {
			want = append(want, fmt.Sprintf("%s#%d", event.Kind(), event.Head().Number))
		}
		// The stream ends at the Run's run_ended.
		if event.Kind() == core.EventKindRunEnded {
			break
		}
	}
	if len(got) < 3*calls || !slices.Equal(got, want) {
		diff := 0
		for diff < len(got) && diff < len(want) && got[diff] == want[diff] {
			diff++
		}
		t.Fatalf("the SSE stream's stored Events differ from the Record's: %d against %d, first difference at %d", len(got), len(want), diff)
	}
}

// bulkRunSession makes a Runner whose model calls a tool calls times in one
// Turn, and a Session of it.
func bulkRunSession(t *testing.T, calls int) (*host.Runner, record.Info) {
	t.Helper()
	uses := make([]models.ToolCall, calls)
	for i := range uses {
		uses[i] = models.ToolCall{ID: models.ToolCallID(fmt.Sprintf("call-%d", i)), ToolID: "lookup", Arguments: []byte(`{}`)}
	}
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: memStore(),
	}, []profile.AgentProfile{{
		Name:  "bulk",
		Model: testkit.NewFakeModel(testkit.ToolCalls(uses...), testkit.Text("done")),
		Tools: []models.Tool{testkit.NewFakeTool("lookup", "found")},
	}}...))
	if err != nil {
		t.Fatal(err)
	}
	s, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "bulk"})
	if err != nil {
		t.Fatal(err)
	}
	return runner, s
}

// settledEvents waits for the Run of session id to end and returns its stored
// Events. w is the stalled client, for the failure message.
func settledEvents(t *testing.T, runner *host.Runner, id string, w *stalledWriter) []core.Event {
	t.Helper()
	var stored []core.Event
	var err error
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		stored, err = runner.Events(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if endedIn(stored) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !endedIn(stored) {
		t.Fatalf("the Run did not settle while the client was not reading: %d stored Events, body %.200q", len(stored), w.text())
	}
	return stored
}

// storedFramesOf reads an SSE body and returns "kind#number" for each stored
// Event in it, and the kind of the last event frame.
func storedFramesOf(t *testing.T, body string) (got []string, last string) {
	t.Helper()
	for _, fr := range readAll(strings.NewReader(body)) {
		if fr.event != "" {
			last = fr.event
		}
		if fr.data == "" || last == "result" || last == "error" || last == "reconnect" {
			continue
		}
		event, err := core.UnmarshalEvent([]byte(fr.data))
		if err != nil {
			t.Fatalf("bad event %q: %v", fr.data, err)
		}
		if event.Class() == core.EventClassStored {
			got = append(got, fmt.Sprintf("%s#%d", event.Kind(), event.Head().Number))
		}
	}
	return got, last
}
