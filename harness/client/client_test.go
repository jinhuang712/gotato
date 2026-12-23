package client

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/record"
)

// shortDir returns a fresh directory with a short path: a Unix socket's path
// is limited to about 100 bytes, which t.TempDir can pass on macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "gc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// serveSocket serves h on a Unix socket at path until the test ends.
func serveSocket(t *testing.T, path string, h http.Handler) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
}

// request is what the fake server saw.
type request struct {
	method, path, body string
}

// fake answers every request with a fixed status and body and records it.
type fake struct {
	mu       sync.Mutex
	seen     []request
	status   int
	response string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	f.mu.Lock()
	f.seen = append(f.seen, request{method: r.Method, path: path, body: string(body)})
	status, response := f.status, f.response
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, response)
}

func (f *fake) last() request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seen[len(f.seen)-1]
}

// newFake starts a fake server on a Unix socket and returns its Client.
func newFake(t *testing.T) (*fake, *Client) {
	t.Helper()
	f := &fake{status: http.StatusOK}
	socket := filepath.Join(shortDir(t), "d.sock")
	serveSocket(t, socket, f)
	return f, New(Config{Socket: socket})
}

func TestCallsSendTheirMethodPathAndBody(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name, response     string
		call               func(*Client) (any, error)
		method, path, body string
		want               any
	}{
		{"status", `{"pid":7,"version":"v1"}`, func(c *Client) (any, error) { return c.Status(ctx) },
			"GET", "/daemon/v1/status", "", contract.Status{PID: 7, Version: "v1"}},
		{"catalog", `{"key_set":true,"default_model":"m"}`, func(c *Client) (any, error) { return c.Catalog(ctx, "/w s") },
			"GET", "/daemon/v1/catalog?workspace=%2Fw+s", "", contract.Catalog{KeySet: true, DefaultModel: "m"}},
		{"sessions", `{"sessions":[{"id":"a","title":"T"}]}`, func(c *Client) (any, error) { return c.Sessions(ctx) },
			"GET", "/daemon/v1/sessions", "", []contract.SessionInfo{{ID: "a", Title: "T"}}},
		{"search", `{"sessions":[{"session":{"id":"a","title":"T"},"count":1,"matches":[{"item":"u1","by":"agent","text":"a refund"}]}]}`,
			func(c *Client) (any, error) {
				return c.Search(ctx, contract.SearchQuery{Text: "a refund", By: contract.SaidByAgent})
			}, "GET", "/daemon/v1/search?by=agent&q=a+refund", "",
			contract.SearchResult{Sessions: []contract.SessionFound{{
				Session: contract.SessionInfo{ID: "a", Title: "T"}, Count: 1,
				Matches: []contract.Match{{Item: "u1", By: contract.SaidByAgent, Text: "a refund"}},
			}}}},
		{"new session", `{"id":"b","workspace":"/w"}`, func(c *Client) (any, error) {
			return c.NewSession(ctx, contract.NewSession{Workspace: "/w", Parent: "a"})
		}, "POST", "/daemon/v1/sessions", `{"workspace":"/w","parent":"a"}`, contract.SessionInfo{ID: "b", Workspace: "/w"}},
		{"prompt", ``, func(c *Client) (any, error) {
			return nil, c.Prompt(ctx, "s/1", contract.Prompt{Text: "hi", Model: "m"})
		},
			"POST", "/daemon/v1/sessions/s%2F1/prompt", `{"text":"hi","model":"m"}`, nil},
		{"send", `{"message_id":"m1","queued":true}`, func(c *Client) (any, error) {
			return c.Send(ctx, "s", contract.Message{Kind: contract.MessageSteer, Text: "x"})
		}, "POST", "/daemon/v1/sessions/s/messages", `{"kind":"steer","text":"x"}`, contract.Sent{MessageID: "m1", Queued: true}},
		{"pause", ``, func(c *Client) (any, error) { return nil, c.Pause(ctx, "s/1") },
			"POST", "/daemon/v1/sessions/s%2F1/pause", "", nil},
		{"resume", ``, func(c *Client) (any, error) { return nil, c.Resume(ctx, "s/1") },
			"POST", "/daemon/v1/sessions/s%2F1/resume", "", nil},
		{"rename", ``, func(c *Client) (any, error) { return nil, c.Rename(ctx, "s", "A title") },
			"POST", "/daemon/v1/sessions/s/title", `{"title":"A title"}`, nil},
		{"fork", `{"id":"b","title":"T (fork)"}`, func(c *Client) (any, error) { return c.Fork(ctx, "s", contract.Fork{Before: "m1"}) },
			"POST", "/daemon/v1/sessions/s/fork", `{"before":"m1"}`, contract.SessionInfo{ID: "b", Title: "T (fork)"}},
		{"tasks", `{"tasks":[{"id":"t1","pid":9}]}`, func(c *Client) (any, error) { return c.Tasks(ctx) },
			"GET", "/daemon/v1/tasks", "", []contract.TaskInfo{{ID: "t1", PID: 9}}},
		{"stop task", ``, func(c *Client) (any, error) { return nil, c.StopTask(ctx, "t1") },
			"POST", "/daemon/v1/tasks/t1/stop", "", nil},
		{"task output", `{"text":"hi","from":3,"next":5,"size":9,"running":true}`, func(c *Client) (any, error) { return c.TaskOutput(ctx, "t/1", -6, 4) },
			"GET", "/daemon/v1/tasks/t%2F1/output?from=-6&max=4", "", contract.TaskOutput{Text: "hi", From: 3, Next: 5, Size: 9, Running: true}},
		{"task output from the start", `{}`, func(c *Client) (any, error) { return c.TaskOutput(ctx, "t1", 0, 0) },
			"GET", "/daemon/v1/tasks/t1/output?from=0", "", contract.TaskOutput{}},
		{"refresh", `{"key_set":true}`, func(c *Client) (any, error) { return c.RefreshCatalog(ctx, "/w") },
			"POST", "/daemon/v1/catalog/refresh?workspace=%2Fw", "", contract.Catalog{KeySet: true}},
		{"provider", `{"provider":{"id":"p","name":"P"},"models":[{"id":"p/m","window_tokens":0,"shown":true}]}`,
			func(c *Client) (any, error) { return c.Provider(ctx, "p") }, "GET", "/daemon/v1/providers/p", "",
			contract.ProviderModels{Provider: contract.ProviderInfo{ID: "p", Name: "P"}, Models: []contract.ShownModel{{ID: "p/m", Shown: true}}}},
		{"add provider", `{"id":"p","name":"P","added":true}`, func(c *Client) (any, error) {
			return c.AddProvider(ctx, contract.NewProvider{ID: "p"})
		}, "POST", "/daemon/v1/providers", `{"id":"p"}`, contract.ProviderInfo{ID: "p", Name: "P", Added: true}},
		{"set key", ``, func(c *Client) (any, error) { return nil, c.SetKey(ctx, "p", "v") },
			"POST", "/daemon/v1/providers/p/key", `{"value":"v"}`, nil},
		{"remove key", ``, func(c *Client) (any, error) { return nil, c.RemoveKey(ctx, "p") },
			"DELETE", "/daemon/v1/providers/p/key", "", nil},
		{"show model", ``, func(c *Client) (any, error) {
			return nil, c.ShowModel(ctx, contract.ShowModel{Model: "p/m", Shown: true})
		}, "POST", "/daemon/v1/models/shown", `{"model":"p/m","shown":true}`, nil},
		{"set default", ``, func(c *Client) (any, error) { return nil, c.SetDefault(ctx, "p/m") },
			"POST", "/daemon/v1/models/default", `{"model":"p/m"}`, nil},
		{"shutdown", ``, func(c *Client) (any, error) { return nil, c.Shutdown(ctx) },
			"POST", "/daemon/v1/shutdown", "", nil},
		{"abort", `{"status":"abort_requested"}`, func(c *Client) (any, error) { return nil, c.Abort(ctx, "s") },
			"POST", "/v1/sessions/s/abort", "", nil},
		{"delete", `{"deleted":true}`, func(c *Client) (any, error) { return nil, c.Delete(ctx, "s") },
			"DELETE", "/v1/sessions/s", "", nil},
		{"compact", `{}`, func(c *Client) (any, error) { return nil, c.Compact(ctx, "s") },
			"POST", "/v1/sessions/s/compact", `{}`, nil},
		{"context", `{"strategy":"full_history","approx_tokens":12}`, func(c *Client) (any, error) { return c.Context(ctx, "s") },
			"GET", "/v1/sessions/s/context", "", record.Report{Strategy: "full_history", ApproxTokens: 12}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, c := newFake(t)
			f.response = tc.response
			got, err := tc.call(c)
			if err != nil {
				t.Fatal(err)
			}
			if seen := f.last(); seen != (request{tc.method, tc.path, tc.body}) {
				t.Fatalf("server saw %+v, want %s %s %s", seen, tc.method, tc.path, tc.body)
			}
			if tc.want != nil && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestHealthy(t *testing.T) {
	f, c := newFake(t)
	f.response = `{"ok":true,"contract":"2"}`
	if !c.Healthy(context.Background()) {
		t.Fatal("a server that answers ok is not healthy")
	}
	if f.last().path != "/healthz" {
		t.Fatalf("path %q", f.last().path)
	}
	f.status = http.StatusServiceUnavailable
	if c.Healthy(context.Background()) {
		t.Fatal("a server that answers 503 is healthy")
	}
	dead := New(Config{Socket: filepath.Join(shortDir(t), "none.sock")})
	if dead.Healthy(context.Background()) {
		t.Fatal("a missing socket is healthy")
	}
}

func TestErrorsMapTheRuntimeErrorJSON(t *testing.T) {
	cases := []struct {
		status   int
		response string
		want     Error
	}{
		{409, `{"code":"busy","message":"a Run is in flight","not_run":true,"retryable":true}`,
			Error{Status: 409, Code: "busy", Message: "a Run is in flight", NotRun: true, Retryable: true}},
		{400, `{"code":"no_api_key","message":"set a key"}`, Error{Status: 400, Code: contract.CodeNoKey, Message: "set a key"}},
		{404, `{"code":"not_found","message":"no such Session"}`, Error{Status: 404, Code: "not_found", Message: "no such Session"}},
		{409, `{"code":"cannot_resume","message":"m","record_epoch":"e2"}`, Error{Status: 409, Code: "cannot_resume", Message: "m", Epoch: "e2"}},
		{502, `bad gateway`, Error{Status: 502, Message: "Bad Gateway"}},
	}
	for _, tc := range cases {
		f, c := newFake(t)
		f.status, f.response = tc.status, tc.response
		err := c.Prompt(context.Background(), "s", contract.Prompt{Text: "x"})
		var got *Error
		if !asError(err, &got) || *got != tc.want {
			t.Fatalf("%d %s: got %#v, want %#v", tc.status, tc.response, err, tc.want)
		}
		if tc.want.Code != "" && !IsCode(err, tc.want.Code) {
			t.Fatalf("IsCode(%q) is false", tc.want.Code)
		}
	}
	if IsCode(io.EOF, "busy") {
		t.Fatal("IsCode is true for an error that is not an *Error")
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	*target = e
	return ok
}

func TestBaseURL(t *testing.T) {
	f := &fake{status: http.StatusOK, response: `{"sessions":[]}`}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := New(Config{BaseURL: srv.URL + "/"})
	if _, err := c.Sessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.last().path != contract.RouteSessions {
		t.Fatalf("path %q", f.last().path)
	}
}

func TestNotices(t *testing.T) {
	socket := filepath.Join(shortDir(t), "d.sock")
	serveSocket(t, socket, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contract.RouteEvents {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		data, _ := json.Marshal(contract.Notice{Kind: contract.NoticeTasks})
		_, _ = io.WriteString(w, ": keepalive\n\nevent: sessions\ndata: {}\n\nevent: tasks\ndata: "+string(data)+"\n\n")
	}))
	n, err := New(Config{Socket: socket}).Notices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Close() }()
	var kinds []string
	for {
		notice, err := n.Next(context.Background())
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, notice.Kind)
	}
	if want := []string{contract.NoticeSessions, contract.NoticeTasks}; !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds %v, want %v", kinds, want)
	}
}

func TestRemoteClientHeadersHTTPClientAndStreamTimeout(t *testing.T) {
	var mu sync.Mutex
	var gotAuth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = append(gotAuth, r.Header.Get("Authorization"))
		mu.Unlock()
		switch r.URL.Path {
		case contract.RuntimeRouteReady:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true}`)
		case contract.RouteSessions:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"sessions":[{"id":"s1"}],"next":"c2"}`)
		case pathOf(contract.RouteSession, "s1"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"s1","workspace":"ws"}`)
		case contract.RouteEvents:
			w.Header().Set("Content-Type", "text/event-stream")
			// Wait past the RPC timeout to prove SSE streams do not inherit HTTPClient.Timeout.
			time.Sleep(120 * time.Millisecond)
			_, _ = io.WriteString(w, "event: sessions\ndata: {}\n\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Gotato-Writer", "http://10.0.0.9:8080")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"code":"not_writer","message":"elsewhere","not_run":true,"retryable":true}`)
		}
	}))
	t.Cleanup(srv.Close)

	headers := http.Header{"Authorization": []string{"Bearer cloud-token"}}
	c := New(Config{
		BaseURL:    srv.URL,
		HTTPClient: &http.Client{Timeout: 60 * time.Millisecond},
		Headers:    headers,
	})
	// Mutating caller headers after New must not affect the Client.
	headers.Set("Authorization", "mutated")

	if !c.Ready(t.Context()) {
		t.Fatal("Ready = false, want true")
	}
	page, err := c.SessionsPage(t.Context(), 10, "c1")
	if err != nil || len(page.Sessions) != 1 || page.Next != "c2" {
		t.Fatalf("SessionsPage = %+v, %v", page, err)
	}
	if one, err := c.Session(t.Context(), "s1"); err != nil || one.ID != "s1" {
		t.Fatalf("Session = %+v, %v", one, err)
	}
	notices, err := c.Notices(t.Context())
	if err != nil {
		t.Fatalf("Notices: %v", err)
	}
	defer func() { _ = notices.Close() }()
	notice, err := notices.Next(t.Context())
	if err != nil || notice.Kind != contract.NoticeSessions {
		t.Fatalf("Notices.Next = %+v, %v, want sessions after RPC timeout", notice, err)
	}
	err = c.Prompt(t.Context(), "s1", contract.Prompt{Text: "hi"})
	var clientErr *Error
	if !IsCode(err, "not_writer") || !errorAs(err, &clientErr) || clientErr.Writer != "http://10.0.0.9:8080" {
		t.Fatalf("not_writer err = %v (%+v), want Writer header", err, clientErr)
	}
	mu.Lock()
	defer mu.Unlock()
	for i, auth := range gotAuth {
		if auth != "Bearer cloud-token" {
			t.Errorf("request %d auth = %q, want Bearer cloud-token", i, auth)
		}
	}
}

func errorAs(err error, target **Error) bool {
	if e, ok := err.(*Error); ok {
		*target = e
		return true
	}
	return false
}

// Remote Client restricts redirects to its configured BaseURL origin by default
// for both RPCs and SSE streams so headers and bodies are never disclosed to
// another host.
func TestRemoteClientRefusesCrossOriginRedirect(t *testing.T) {
	evilHits := 0
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		evilHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(evil.Close)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same-ok":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"sessions":[]}`)
		case contract.RouteSessions:
			http.Redirect(w, r, "/same-ok", http.StatusTemporaryRedirect)
		default:
			http.Redirect(w, r, evil.URL+"/steal", http.StatusTemporaryRedirect)
		}
	}))
	t.Cleanup(srv.Close)

	c := New(Config{
		BaseURL: srv.URL,
		Headers: http.Header{"Authorization": []string{"Bearer secret"}, "X-API-Key": []string{"k"}},
	})
	// Same-origin redirect works.
	if _, err := c.Sessions(t.Context()); err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	// Cross-origin redirect on RPC is refused without contacting evil host.
	err := c.Prompt(t.Context(), "s1", contract.Prompt{Text: "sensitive"})
	var ce *Error
	if !errorAs(err, &ce) || ce.Status != http.StatusTemporaryRedirect {
		t.Fatalf("cross-origin RPC redirect = %v, want 307 *Error", err)
	}
	// Cross-origin redirect on SSE stream is also refused.
	if _, err := c.Notices(t.Context()); !errorAs(err, &ce) || ce.Status != http.StatusTemporaryRedirect {
		t.Fatalf("cross-origin SSE redirect = %v, want 307 *Error", err)
	}
	if evilHits != 0 {
		t.Fatalf("cross-origin redirect contacted evil host %d times, want 0", evilHits)
	}
}

// Config.Headers keys are canonicalized so lowercase header keys do not produce
// duplicate or missed headers.
func TestClientCanonicalizesHeaders(t *testing.T) {
	var gotAuth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = append([]string(nil), r.Header["Authorization"]...)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"sessions":[]}`)
	}))
	t.Cleanup(srv.Close)

	c := New(Config{
		BaseURL: srv.URL,
		Headers: http.Header{"authorization": []string{"Bearer tok"}},
	})
	if _, err := c.Sessions(t.Context()); err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(gotAuth) != 1 || gotAuth[0] != "Bearer tok" {
		t.Fatalf("Authorization headers = %q, want [Bearer tok]", gotAuth)
	}
}
