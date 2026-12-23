package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// anyAddress allows every forward target, for tests whose store is trusted.
func anyAddress(string) bool { return true }

func newServer(t *testing.T) (*httptest.Server, *host.Runner) {
	t.Helper()
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: testkit.MemStore(),
	}, []profile.AgentProfile{
		{Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo"},
		{Name: "demo", Model: testkit.DemoModel{}, ModelName: "demo", Tools: []models.Tool{testkit.DemoEchoTool()}},
	}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	return server, runner
}

func call(t *testing.T, server *httptest.Server, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, server.URL+path, reader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return resp.StatusCode, out.Bytes()
}

// compacted is what the compact route answers, by the names it goes under on the
// wire.
type compacted struct {
	Replaced      bool   `json:"replaced"`
	Reason        string `json:"reason"`
	MessagesAfter int    `json:"messages_after"`
	Compaction    *struct {
		Segment          int    `json:"segment"`
		Recap            string `json:"recap"`
		ReplacedMessages int    `json:"replaced_messages"`
	} `json:"compaction"`
	Merge *struct {
		Merged   bool   `json:"merged"`
		Recap    string `json:"recap"`
		Replaced []int  `json:"replaced"`
	} `json:"merge"`
}

// compact compacts the Session id over HTTP with the request, which the server
// is to accept.
func compact(t *testing.T, server *httptest.Server, id string, request map[string]any) compacted {
	t.Helper()
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", request)
	var out compacted
	if err := json.Unmarshal(body, &out); err != nil || status != http.StatusOK {
		t.Fatalf("compact = %d %s (%v)", status, body, err)
	}
	return out
}

// newSession creates a Session over HTTP and returns its ID.
func newSession(t *testing.T, server *httptest.Server, agent string) string {
	t.Helper()
	status, body := call(t, server, http.MethodPost, "/v1/sessions", map[string]any{"agent": agent})
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || status != http.StatusCreated || created.ID == "" {
		t.Fatalf("create session = %d %s (%v)", status, body, err)
	}
	return created.ID
}

// openAtEnd returns the func that opens gate, once, and calls it when the test
// ends, so that a failed test leaves no model call waiting.
func openAtEnd(t *testing.T, gate chan struct{}) func() {
	t.Helper()
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	return open
}

// gate answers its first call once released, and tells when it starts.
type gate struct {
	started chan struct{}
	release chan struct{}
}

func (g *gate) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if len(request.Messages) == 1 {
		g.started <- struct{}{}
		select {
		case <-g.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return testkit.NewFakeModel(testkit.Text("reply to "+strings.TrimSpace(testkit.UserText(request)))).Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (g *gate) Config() models.ModelConfig { return models.ModelConfig{} }

// instance is one server over a Runner, on a store it shares.
type instance struct {
	server   *httptest.Server
	runner   *host.Runner
	requests atomic.Int64
}

// newInstance starts an instance that advertises no address.
func newInstance(t *testing.T, st store.Store, name string, model models.Model, options ...httpapi.Option) *instance {
	t.Helper()
	in := &instance{server: httptest.NewUnstartedServer(nil)}
	return in.start(t, host.Config{Store: st, Instance: name}, model, options)
}

// newAdvertisedInstance starts an instance that advertises its own address, so
// another instance can forward to it.
func newAdvertisedInstance(t *testing.T, st store.Store, name string, model models.Model, options ...httpapi.Option) *instance {
	t.Helper()
	in := &instance{server: httptest.NewUnstartedServer(nil)}
	address := "http://" + in.server.Listener.Addr().String()
	return in.start(t, host.Config{Store: st, Instance: name, Address: address}, model, options)
}

// start runs the instance's server over a Runner made from cfg.
func (in *instance) start(t *testing.T, cfg host.Config, model models.Model, options []httpapi.Option) *instance {
	t.Helper()
	cfg.Heartbeat = host.Heartbeat{TTL: 5 * time.Second, Wait: 3 * time.Second}
	runner, err := host.New(workload.WithAgents(cfg, []profile.AgentProfile{{Name: "echo", Model: model}}...))
	if err != nil {
		t.Fatal(err)
	}
	in.runner = runner
	handler := httpapi.New(runner, options...)
	in.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in.requests.Add(1)
		handler.ServeHTTP(w, r)
	})
	in.server.Start()
	t.Cleanup(func() {
		in.server.Close()
		_ = runner.Close(context.Background())
	})
	return in
}

func (in *instance) post(t *testing.T, path string, body any, headers ...string) (*http.Response, []byte) {
	t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, in.server.URL+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return resp, out.Bytes()
}

// running starts a Run on the instance that the model holds, and returns the
// Session and a function that waits for the Run.
func running(t *testing.T, in *instance, g *gate) (string, func() host.RunResponse) {
	t.Helper()
	s, err := in.runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := in.runner.Run(context.Background(), host.RunRequest{SessionID: s.ID, Prompt: "hello"})
		done <- result
	}()
	select {
	case <-g.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the Run never reached the model")
	}
	return s.ID, func() host.RunResponse {
		select {
		case result := <-done:
			return result
		case <-time.After(5 * time.Second):
			t.Fatal("the Run did not settle")
			return host.RunResponse{}
		}
	}
}

func newGate() *gate { return &gate{started: make(chan struct{}, 4), release: make(chan struct{})} }

// serverClient is a client of one test server.
type serverClient struct{ server *httptest.Server }

// send makes a request with extra headers and returns the whole response.
func (c serverClient) send(t *testing.T, method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, c.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return resp, out.Bytes()
}

// via makes the client of server.
func via(server *httptest.Server) serverClient { return serverClient{server} }
