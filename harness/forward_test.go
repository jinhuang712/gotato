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
)

// Two cluster nodes sharing a Store without Unix sockets forward live SSE
// streams, messages, renames, and aborts over HTTP using Liveness.Address,
// preserving caller headers and reporting accurate Running status across nodes.
func TestHTTPClusterForwarding(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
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
	testkit.Eventually(t, "podB list shows session running", func() bool {
		list, err := podB.client.Sessions(ctx)
		return err == nil && len(list) == 1 && list[0].Running
	})
	testkit.Eventually(t, "podB forwards live text deltas from podA", func() bool {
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
	testkit.Eventually(t, "aborted run ends on watch", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(ended) > 0 && ended[0] == core.RunStatusCanceled
	})
	testkit.Eventually(t, "podB list shows session idle with updated title", func() bool {
		list, err := podB.client.Sessions(ctx)
		return err == nil && len(list) == 1 && !list[0].Running && list[0].Title == "Renamed via B"
	})
}

// Without forwarding allowed, mutating requests for a Session running on
// another live Instance answer 409 not_writer with Gotato-Writer set and never
// dial a disallowed address.
func TestHTTPClusterDisallowedForwardReturnsNotWriter(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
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
	testkit.Eventually(t, "podA holds claim", func() bool {
		_, ok, _ := podB.h.writerElsewhere(ctx, s.ID)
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

	shared := newSplitStore()
	podB := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), func(string) bool { return true })
	ctx := t.Context()
	s, err := podB.client.NewSession(ctx, contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	heldByPeer(t, shared, s.ID, "remote-peer", peer.URL)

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
	if resp3.StatusCode != http.StatusBadGateway || body3.Code != string(codeForwardFailed) {
		t.Fatalf("3xx peer answer = %d %+v, want 502 %s", resp3.StatusCode, body3, codeForwardFailed)
	}

	// Non-message route enforces 1 MiB limit and answers 413 body_too_large.
	huge := `{"title":"` + strings.Repeat("a", contract.MaxBodyBytes+1024) + `"}`
	reqBig, _ := http.NewRequestWithContext(ctx, http.MethodPost, podB.server.URL+path(contract.RouteTitle, s.ID), strings.NewReader(huge))
	respBig, err := podB.server.Client().Do(reqBig)
	if err != nil {
		t.Fatal(err)
	}
	var bodyBig errorBody
	_ = json.NewDecoder(respBig.Body).Decode(&bodyBig)
	_ = respBig.Body.Close()
	if respBig.StatusCode != http.StatusRequestEntityTooLarge || bodyBig.Code != string(codeBodyTooLarge) {
		t.Fatalf("oversized rename = %d %+v, want 413 %s", respBig.StatusCode, bodyBig, codeBodyTooLarge)
	}
}

// Draining a proxy cancels an active HTTP-forwarded SSE stream promptly even
// when StreamPoll is negative (polling disabled).
func TestForwardedStreamEndsOnProxyDrain(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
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
	testkit.Eventually(t, "podA holds claim", func() bool {
		_, ok, _ := podB.writerElsewhere(ctx, s.ID)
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

	drainCtx, cancel := context.WithTimeout(ctx, testkit.HangLimit)
	defer cancel()
	if err := podB.Drain(drainCtx); err != nil {
		t.Fatalf("podB Drain: %v", err)
	}
	select {
	case <-done:
	case <-time.After(testkit.HangLimit):
		t.Fatal("forwarded SSE stream stayed open after proxy Drain")
	}
	_ = podA.client.Abort(ctx, s.ID)
}

// What another Instance answered is forgotten here for a delete of the Session,
// and for no other request that deletes something under it.
func TestARelayedDeleteForgetsTheSessionHere(t *testing.T) {
	t.Parallel()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(peer.Close)
	shared := newSplitStore()
	pod := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("ok")), func(string) bool { return true })
	s, err := pod.client.NewSession(t.Context(), contract.NewSession{Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	heldByPeer(t, shared, s.ID, "remote-peer", peer.URL)
	remove := func(route string) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, pod.server.URL+strings.Replace(path(route, s.ID), "{message}", "m1", 1), http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		answer, err := pod.server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = answer.Body.Close()
		if answer.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE %s = %d, want the peer's 204", route, answer.StatusCode)
		}
	}
	remove(contract.RouteMessage)
	if _, known := pod.h.sessions.factsOf(s.ID); !known {
		t.Error("a message taken back elsewhere made the Session forgotten here")
	}
	remove(contract.RuntimeRouteSession)
	if _, known := pod.h.sessions.factsOf(s.ID); known {
		t.Error("a Session deleted elsewhere is still known here")
	}
}
