package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// WithForwarding promises that "a forward goes only to an address
// for which allow returns true; Gotato connects to nothing else". The default
// client follows redirects, so an allowed writer that answers 307 sends the
// caller's headers (its credentials) and the body to a host allow never saw.
func TestForwardDoesNotFollowARedirectOutOfTheAllowList(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		elsewhere.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer other.Close()
	writerAddr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer writerAddr.Close()

	store := memStore()
	entered, release := make(chan struct{}), make(chan struct{})
	slow := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		close(entered)
		select {
		case <-release:
			return testkit.Text("done"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	a := forwardRunner(t, store, profile.AgentProfile{Name: "a", Model: slow}, func(c *host.Config) { c.Instance = "a"; c.Address = writerAddr.URL })
	b := forwardRunner(t, store, profile.AgentProfile{Name: "a", Model: testkit.EchoModel{}}, func(c *host.Config) { c.Instance = "b" })
	handlerB := httpapi.New(b, httpapi.WithForwarding(nil, func(address string) bool { return address == writerAddr.URL }))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "go"}) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the writer's model call")
	}
	defer close(release)

	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+s.ID+"/messages", bytes.NewBufferString(`{"text":"hi"}`))
	req.Header.Set("X-Api-Key", "secret-of-the-caller")
	rec := httptest.NewRecorder()
	handlerB.ServeHTTP(rec, req)
	if n := elsewhere.Load(); n != 0 {
		t.Errorf("the forward reached a host outside the allow list %d time(s) (answer %d)", n, rec.Code)
	}
}

func forwardRunner(t *testing.T, st store.Store, agent profile.AgentProfile, mutate func(*host.Config)) *host.Runner {
	t.Helper()
	cfg := workload.WithAgents(host.Config{Store: st, Heartbeat: host.Heartbeat{TTL: time.Second, Wait: 30 * time.Millisecond}}, []profile.AgentProfile{agent}...)
	mutate(&cfg)
	r, err := host.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	return r
}

// embedderForward is an embedder that forwards a message it was not the writer
// of, with its own HTTP client. forwarded says the request came forwarded once
// already, so it goes no further.
type embedderForward struct {
	runner    *host.Runner
	client    *http.Client
	forwarded bool
}

// message is how an embedder forwards a message it was not the writer of, with
// its own HTTP client (FEATURES.md → F9.5.2).
func (e embedderForward) message(ctx context.Context, req host.MessageRequest) (*http.Response, error) {
	_, err := e.runner.Send(ctx, req)
	addr, ok := host.WriterOf(err)
	if !ok || addr == "" || e.forwarded {
		return nil, err // not a not_writer, nowhere to go, or already forwarded once
	}
	body, _ := json.Marshal(map[string]string{"kind": string(req.Kind), "text": req.Text})
	hr, _ := http.NewRequestWithContext(ctx, http.MethodPost, addr+"/v1/sessions/"+req.SessionID+"/messages", bytes.NewReader(body))
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set(httpapi.ForwardedHeader, "true") // the writer never forwards it again
	return e.client.Do(hr)                         // your own client, timeout and credentials
}

func TestEmbedderForwardsANotWriterMessageWithItsOwnClient(t *testing.T) {
	store := memStore()
	g := newGate()
	a := newAdvertisedInstance(t, store, "instance-a", g)
	b := newAdvertisedInstance(t, store, "instance-b", testkit.EchoModel{})
	id, wait := running(t, a, g)

	resp, err := embedderForward{b.runner, http.DefaultClient, false}.message(context.Background(), host.MessageRequest{SessionID: id, Kind: host.MessageKindSteer, Text: "via the embedder"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("forwarded message = %d, want the writer's 202", resp.StatusCode)
	}
	close(g.release)
	wait()
}
