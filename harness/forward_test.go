package harness

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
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
	"github.com/jinhuang712/gotato/runtime/record"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func closedLoopbackURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr
}

// A refused TCP dial to a live remote writer must return 409 not_writer
// (never fall back locally), and takeOver / Close must never claim or
// interrupt a live remote Run.
func TestRefusedForwardAndTakeOverNeverInterruptLiveRun(t *testing.T) {
	t.Parallel()
	mem := store.NewMemoryStore()
	shared := store.Store{
		Records:  splitRecords{records: mem, lister: mem},
		Liveness: splitLiveness{liveness: mem},
	}
	unreachable := closedLoopbackURL(t)
	mA := streamModel{says: make(chan models.ModelEvent, 4)}
	podA, err := New(Config{
		Store:   shared,
		Address: unreachable,
		Models:  &memoryModels{key: "k", defaultModel: "db/model-1", model: mA},
	})
	if err != nil {
		t.Fatalf("podA New: %v", err)
	}
	t.Cleanup(func() { _ = podA.Close(context.Background()) })

	allowAll := func(string) bool { return true }
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("b")), allowAll)

	ctx := t.Context()
	s, err := podB.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	if err := podA.startRun(ctx, s.ID, contract.Prompt{Text: "stay alive"}); err != nil {
		t.Fatalf("podA startRun: %v", err)
	}
	eventually(t, "podA holds live claim", func() bool {
		_, ok := podB.h.activeWriter(ctx, s.ID)
		return ok
	})

	// Rename hitting podB when dial to podA is refused must answer 409 not_writer.
	err = podB.client.Rename(ctx, s.ID, "Should Not Claim")
	var ce *client.Error
	if !errors.As(err, &ce) || ce.Status != http.StatusConflict || ce.Code != string(host.CodeNotWriter) || ce.Writer != unreachable {
		t.Fatalf("Rename on refused dial = %v, want 409 not_writer writer=%s", err, unreachable)
	}

	// Direct takeOverBounded on podB must refuse to claim podA's live Record.
	if err := podB.h.takeOverBounded(ctx, s.ID, nil, func(rec *record.Record) { rec.Set("bad", "1") }); !errors.Is(err, errHolderAlive) {
		t.Fatalf("takeOverBounded on live remote run = %v, want errHolderAlive", err)
	}

	// PodA's Run must still be alive and finish cleanly when released.
	mA.say("still running")
	mA.says <- models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}
	close(mA.says)
	eventually(t, "podA finishes cleanly without interruption", func() bool {
		rec, err := store.Open(ctx, shared.Records, s.ID)
		if err != nil {
			return false
		}
		runs := rec.Runs()
		return len(runs) == 1 && runs[0].Status == core.RunStatusCompleted
	})
}

// Forwarded HTTP responses reject 3xx redirects, strip RFC 9110 hop-by-hop
// headers, and enforce route-specific body limits (413 body_too_large).
func TestForwardSecurityHeadersRedirectsAndBodyLimits(t *testing.T) {
	t.Parallel()
	var sawHopHeader string
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawHopHeader = r.Header.Get("X-Hop-Secret") + r.Header.Get("Proxy-Authorization")
		if strings.HasSuffix(r.URL.Path, "/redirect") || r.Header.Get("X-Want-Redirect") != "" {
			http.Redirect(w, r, "http://evil.example/steal", http.StatusTemporaryRedirect)
			return
		}
		w.Header().Add("Connection", "X-Resp-Hop")
		w.Header().Set("X-Resp-Hop", "drop-me")
		w.Header().Set("X-End-To-End", "keep-me")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(peer.Close)

	mem := store.NewMemoryStore()
	shared := store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), func(string) bool { return true })
	ctx := t.Context()
	s, err := podB.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	if err := shared.Liveness.Beat(ctx, store.InstanceRow{ID: "remote-peer", Address: peer.URL}, time.Minute); err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriter(ctx, shared.Records, s.ID, "remote-peer")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Release(context.Background()) })

	// Hop-by-hop request & response headers are stripped; end-to-end survives.
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, podB.server.URL+path(contract.RouteTitle, s.ID), strings.NewReader(`{"title":"ok"}`))
	req.Header.Add("Connection", "X-Hop-Secret")
	req.Header.Set("X-Hop-Secret", "secret")
	req.Header.Set("Proxy-Authorization", "Basic abc")
	resp, err := podB.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || sawHopHeader != "" || resp.Header.Get("X-Resp-Hop") != "" || resp.Header.Get("X-End-To-End") != "keep-me" {
		t.Fatalf("hop filtering: status=%d sawHop=%q respHop=%q endToEnd=%q", resp.StatusCode, sawHopHeader, resp.Header.Get("X-Resp-Hop"), resp.Header.Get("X-End-To-End"))
	}

	// 3xx from peer becomes 502 forward_failed, never relayed.
	req3, _ := http.NewRequestWithContext(ctx, http.MethodPost, podB.server.URL+path(contract.RouteTitle, s.ID), strings.NewReader(`{"title":"ok"}`))
	req3.Header.Set("X-Want-Redirect", "1")
	resp3, err := podB.server.Client().Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	var body3 errorBody
	_ = json.NewDecoder(resp3.Body).Decode(&body3)
	_ = resp3.Body.Close()
	if resp3.StatusCode != http.StatusBadGateway || body3.Code != codeForwardFailed {
		t.Fatalf("3xx peer answer = %d %+v, want 502 %s", resp3.StatusCode, body3, codeForwardFailed)
	}

	// Non-message route enforces 1 MiB limit and answers 413 body_too_large.
	huge := `{"title":"` + strings.Repeat("a", maxBody+1024) + `"}`
	reqBig, _ := http.NewRequestWithContext(ctx, http.MethodPost, podB.server.URL+path(contract.RouteTitle, s.ID), strings.NewReader(huge))
	respBig, err := podB.server.Client().Do(reqBig)
	if err != nil {
		t.Fatal(err)
	}
	var bodyBig errorBody
	_ = json.NewDecoder(respBig.Body).Decode(&bodyBig)
	_ = respBig.Body.Close()
	if respBig.StatusCode != http.StatusRequestEntityTooLarge || bodyBig.Code != codeBodyTooLarge {
		t.Fatalf("oversized rename = %d %+v, want 413 %s", respBig.StatusCode, bodyBig, codeBodyTooLarge)
	}
}

// Draining a proxy cancels an active HTTP-forwarded SSE stream promptly even
// when StreamPoll is negative (polling disabled).
func TestForwardedStreamEndsOnProxyDrain(t *testing.T) {
	t.Parallel()
	mem := store.NewMemoryStore()
	shared := store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}
	mA := streamModel{says: make(chan models.ModelEvent, 4)}
	allowAll := func(string) bool { return true }
	podA := newClusterNode(t, shared, mA, allowAll)

	var handler http.Handler
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(srvB.Close)
	podB, err := New(Config{
		Store:      shared,
		Address:    srvB.URL,
		Forward:    &ForwardConfig{Allow: allowAll},
		StreamPoll: -1,
		Models:     &memoryModels{key: "k", defaultModel: "db/model-1", model: testkit.NewFakeModel(testkit.Text("b"))},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler = podB.Handler()
	t.Cleanup(func() { _ = podB.Close(context.Background()) })

	ctx := t.Context()
	s, err := podA.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	if err := podA.client.Prompt(ctx, s.ID, contract.Prompt{Text: "stream"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "podA holds claim", func() bool {
		_, ok := podB.activeWriter(ctx, s.ID)
		return ok
	})

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srvB.URL+path(contract.RuntimeRouteStream, s.ID), http.NoBody)
	resp, err := srvB.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		close(done)
	}()

	drainCtx, cancel := context.WithTimeout(ctx, waitFor)
	defer cancel()
	if err := podB.Drain(drainCtx); err != nil {
		t.Fatalf("podB Drain: %v", err)
	}
	select {
	case <-done:
	case <-time.After(waitFor):
		t.Fatal("forwarded SSE stream stayed open after proxy Drain")
	}
	_ = podA.client.Abort(ctx, s.ID)
}

type twoModelAdapter struct {
	factoryModels

	models map[string]models.Model
}

func (m *twoModelAdapter) Catalog() contract.Catalog {
	return contract.Catalog{
		KeySet:        true,
		DefaultModel:  "db/model-1",
		DefaultEffort: "",
	}
}
func (m *twoModelAdapter) Choose(id, effort string) (string, string, bool, bool) {
	if _, ok := m.models[id]; !ok {
		return "", "", false, false
	}
	return id, effort, true, true
}
func (m *twoModelAdapter) Model(id, _ string) models.Model { return m.models[id] }

// An idle Session created with a non-default model/effort on podA can be
// inspected (/context) and compacted (/compact) on podB, and search agrees
// with listing on remote Running state.
func TestCrossInstanceNonDefaultProfileAndSearchRunning(t *testing.T) {
	t.Parallel()
	mem := store.NewMemoryStore()
	shared := store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}
	m1 := testkit.NewFakeModel(testkit.Text("ok"))
	m2 := streamModel{says: make(chan models.ModelEvent, 8)}
	adapterA := &twoModelAdapter{models: map[string]models.Model{"db/model-1": m1, "db/model-2": m2}}
	adapterB := &twoModelAdapter{models: map[string]models.Model{"db/model-1": m1, "db/model-2": testkit.NewFakeModel(testkit.Text("recap"))}}

	mkNode := func(ad Models) (*Harness, *httptest.Server, *client.Client) {
		var h *Harness
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Handler().ServeHTTP(w, r) }))
		t.Cleanup(srv.Close)
		var err error
		h, err = New(Config{Store: shared, Address: srv.URL, Models: ad})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		return h, srv, client.New(client.Config{BaseURL: srv.URL})
	}
	_, _, cliA := mkNode(adapterA)
	_, _, cliB := mkNode(adapterB)

	ctx := t.Context()
	s, err := cliA.NewSession(ctx, contract.NewSession{Workspace: "ws", Model: "db/model-2", Effort: "low"})
	if err != nil {
		t.Fatalf("NewSession with non-default profile: %v", err)
	}
	// Idle Session with non-default profile on podB: /context and /compact succeed.
	if _, err := cliB.Context(ctx, s.ID); err != nil {
		t.Fatalf("podB Context on idle non-default profile: %v", err)
	}
	if err := cliB.Compact(ctx, s.ID); err != nil {
		t.Fatalf("podB Compact on idle non-default profile: %v", err)
	}

	// While podA runs a prompt containing "pineapple", podB's search reports Running == true.
	if err := cliA.Prompt(ctx, s.ID, contract.Prompt{Text: "pineapple express"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "podB search shows Running == true", func() bool {
		res, err := cliB.Search(ctx, contract.SearchQuery{Text: "pineapple"})
		return err == nil && len(res.Sessions) == 1 && res.Sessions[0].Session.Running
	})
	_ = cliA.Abort(ctx, s.ID)
}

// When dialing a live remote writer for SSE fails (connection refused),
// following falls back to local replay with source="" so watchRemoteStream
// detects the remote writer and emits a moved reconnect frame.
func TestRefusedSSEFallsBackAndSignalsMoved(t *testing.T) {
	t.Parallel()
	mem := store.NewMemoryStore()
	shared := store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), func(string) bool { return true })
	ctx := t.Context()
	s, err := podB.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	unreachable := closedLoopbackURL(t)
	if err := shared.Liveness.Beat(ctx, store.InstanceRow{ID: "remote-refused", Address: unreachable}, time.Minute); err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriter(ctx, shared.Records, s.ID, "remote-refused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Release(context.Background()) })

	reqCtx, cancel := context.WithTimeout(ctx, waitFor)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, podB.server.URL+path(contract.RuntimeRouteStream, s.ID), http.NoBody)
	resp, err := podB.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read fallback stream: %v", err)
	}
	if !strings.Contains(string(body), `event: reconnect`) || !strings.Contains(string(body), contract.WhyMoved) {
		t.Fatalf("fallback stream did not emit moved reconnect:\n%s", string(body))
	}
}
