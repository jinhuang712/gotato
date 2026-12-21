package harness

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

type streamModel struct {
	says chan models.ModelEvent
}

func (m streamModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return m, nil
}
func (m streamModel) Config() models.ModelConfig { return models.ModelConfig{} }
func (m streamModel) Close() error               { return nil }
func (m streamModel) Recv(ctx context.Context) (models.ModelEvent, error) {
	select {
	case ev, open := <-m.says:
		if !open {
			return models.ModelEvent{}, io.EOF
		}
		return ev, nil
	case <-ctx.Done():
		return models.ModelEvent{}, ctx.Err()
	}
}

func (m streamModel) say(text string) {
	m.says <- models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: text}
}

type clusterNode struct {
	h      *Harness
	server *httptest.Server
	client *client.Client
	mu     sync.Mutex
	auths  []string
}

func newClusterNode(t *testing.T, shared store.Store, model models.Model, allow func(string) bool) *clusterNode {
	t.Helper()
	node := &clusterNode{}
	var handler http.Handler
	node.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" {
			node.mu.Lock()
			node.auths = append(node.auths, auth)
			node.mu.Unlock()
		}
		handler.ServeHTTP(w, r)
	}))
	var fwd *ForwardConfig
	if allow != nil {
		fwd = &ForwardConfig{Allow: allow}
	}
	h, err := New(Config{
		Store:      shared,
		Address:    node.server.URL,
		Forward:    fwd,
		StreamPoll: 25 * time.Millisecond,
		Models:     &memoryModels{key: "k", defaultModel: "db/model-1", model: model},
	})
	if err != nil {
		node.server.Close()
		t.Fatalf("New: %v", err)
	}
	handler = h.Handler()
	node.h = h
	node.client = client.New(client.Config{BaseURL: node.server.URL})
	t.Cleanup(func() {
		node.server.CloseClientConnections()
		node.server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), waitFor)
		defer cancel()
		if err := h.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return node
}

// Two cluster nodes sharing a Store without Unix sockets forward live SSE
// streams, messages, renames, and aborts over HTTP using Liveness.Address,
// preserving caller headers and reporting accurate Running status across nodes.
func TestHTTPClusterForwarding(t *testing.T) {
	mem := store.NewMemoryStore()
	shared := store.Store{
		Records:  splitRecords{records: mem, lister: mem},
		Liveness: splitLiveness{liveness: mem},
	}
	allowLocal := func(addr string) bool { return strings.HasPrefix(addr, "http://127.0.0.1:") }
	mA := streamModel{says: make(chan models.ModelEvent, 16)}
	podA := newClusterNode(t, shared, mA, allowLocal)
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("from-b")), allowLocal)

	ctx := t.Context()
	s, err := podA.client.NewSession(ctx, contract.NewSession{Workspace: "cloud-ws"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	// Watch on podB before podA starts the Run so podB must move and forward the stream.
	var mu sync.Mutex
	var deltas strings.Builder
	var ended []core.RunStatus
	watchCtx, stopWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		_ = podB.client.Watch(watchCtx, s.ID, client.Watcher{
			Apply: func(e core.Event) {
				mu.Lock()
				defer mu.Unlock()
				switch ev := e.(type) {
				case core.TextDelta:
					deltas.WriteString(ev.Text)
				case core.RunEnded:
					ended = append(ended, ev.Status)
				}
			},
		})
	}()
	t.Cleanup(func() { stopWatch(); <-watchDone })

	if err := podA.client.Prompt(ctx, s.ID, contract.Prompt{Text: "hello"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	eventually(t, "podB list shows session running", func() bool {
		list, err := podB.client.Sessions(ctx)
		return err == nil && len(list) == 1 && list[0].Running
	})
	eventually(t, "podB forwards live text deltas from podA", func() bool {
		mA.say("live ")
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(deltas.String(), "live ")
	})

	// Send Steer with Authorization header to podB and confirm it reaches podA.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, podB.server.URL+path(contract.RouteMessages, s.ID), strings.NewReader(`{"kind":"steer","text":"focus"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer tok-123")
	resp, err := podB.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sent contract.Sent
	_ = json.NewDecoder(resp.Body).Decode(&sent)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || !sent.Queued {
		t.Fatalf("forwarded steer = %d %+v, want 202 queued", resp.StatusCode, sent)
	}
	podA.mu.Lock()
	sawAuth := len(podA.auths) > 0 && podA.auths[len(podA.auths)-1] == "Bearer tok-123"
	podA.mu.Unlock()
	if !sawAuth {
		t.Errorf("podA did not receive forwarded Authorization header: %v", podA.auths)
	}

	if err := podB.client.Rename(ctx, s.ID, "Renamed via B"); err != nil {
		t.Fatalf("Rename via B: %v", err)
	}
	if err := podB.client.Abort(ctx, s.ID); err != nil {
		t.Fatalf("Abort via B: %v", err)
	}
	eventually(t, "aborted run ends on watch", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(ended) > 0 && ended[0] == core.RunStatusCanceled
	})
	eventually(t, "podB list shows session idle with updated title", func() bool {
		list, err := podB.client.Sessions(ctx)
		return err == nil && len(list) == 1 && !list[0].Running && list[0].Title == "Renamed via B"
	})
}

// Without forwarding allowed, mutating requests for a Session running on
// another live Instance answer 409 not_writer with Gotato-Writer set and never
// dial a disallowed address.
func TestHTTPClusterDisallowedForwardReturnsNotWriter(t *testing.T) {
	mem := store.NewMemoryStore()
	shared := store.Store{
		Records:  splitRecords{records: mem, lister: mem},
		Liveness: splitLiveness{liveness: mem},
	}
	mA := streamModel{says: make(chan models.ModelEvent, 4)}
	podA := newClusterNode(t, shared, mA, nil)
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("b")), func(string) bool { return false })

	ctx := t.Context()
	s, err := podA.client.NewSession(ctx, contract.NewSession{Workspace: "cloud-ws"})
	if err != nil {
		t.Fatal(err)
	}
	if err := podA.client.Prompt(ctx, s.ID, contract.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "podA holds claim", func() bool {
		_, ok := podB.h.activeWriter(ctx, s.ID)
		return ok
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, podB.server.URL+path(contract.RouteMessages, s.ID), strings.NewReader(`{"kind":"steer","text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := podB.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body errorBody
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusConflict || body.Code != string(host.CodeNotWriter) || body.Writer != podA.server.URL {
		t.Fatalf("message on non-writer = %d %+v, want 409 not_writer writer=%s", resp.StatusCode, body, podA.server.URL)
	}
	if resp.Header.Get(httpapi.WriterHeader) != podA.server.URL || resp.Header.Get(httpapi.NotRunHeader) != "true" || resp.Header.Get(httpapi.RetryableHeader) != "true" {
		t.Errorf("headers = writer:%q not_run:%q retryable:%q", resp.Header.Get(httpapi.WriterHeader), resp.Header.Get(httpapi.NotRunHeader), resp.Header.Get(httpapi.RetryableHeader))
	}
	_ = podA.client.Abort(ctx, s.ID)
}

// Multi-instance cache coherence: podB refreshes facts before Fork/Rename when
// podA mutated the Session, and re-settles a Session that later crashed on
// another instance even if podB had settled it earlier.
func TestMultiInstanceCacheCoherenceAndResettle(t *testing.T) {
	mem := store.NewMemoryStore()
	shared := store.Store{
		Records:  splitRecords{records: mem, lister: mem},
		Liveness: splitLiveness{liveness: mem},
	}
	podA := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), nil)
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), nil)

	ctx := t.Context()
	s, err := podA.client.NewSession(ctx, contract.NewSession{Workspace: "ws-1"})
	if err != nil {
		t.Fatal(err)
	}
	// Warm podB's caches (facts + settled) on the initial state.
	if _, err := podB.client.Context(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := podB.client.Sessions(ctx); err != nil {
		t.Fatal(err)
	}

	// podA renames the Session while podB holds the old cached title.
	if err := podA.client.Rename(ctx, s.ID, "Title From A"); err != nil {
		t.Fatal(err)
	}
	forked, err := podB.client.Fork(ctx, s.ID, contract.Fork{})
	if err != nil {
		t.Fatal(err)
	}
	if forked.Title != "Title From A (fork)" {
		t.Errorf("forked title on podB = %q, want %q", forked.Title, "Title From A (fork)")
	}

	// Simulate another pod crashing mid-Run on s AFTER podB already marked s settled once.
	writer, err := store.OpenWriter(ctx, shared.Records, s.ID, "crashed-pod-2")
	if err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader(models.SessionID(s.ID), "run-crash", 1)
	writer.Record().Emit(core.RunStarted{Header: head})
	writer.Record().Emit(core.MessageCommitted{Header: head, Message: models.UserMessage("boom"), Source: "prompt"})
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// podB must re-settle the crashed Run despite having settled s earlier.
	if _, err := podB.client.Context(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	rec, err := store.Open(ctx, shared.Records, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := rec.Runs()
	if len(runs) == 0 || runs[len(runs)-1].Status != core.RunStatusFailed {
		t.Fatalf("runs after podB re-settle = %+v, want last run failed/interrupted", runs)
	}
	if _, held := rec.Holder(); held {
		t.Error("crashed session still held after podB re-settle")
	}
}
