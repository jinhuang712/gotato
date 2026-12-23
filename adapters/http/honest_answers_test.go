package http_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// failureBody is the body of an error answer.
type failureBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	NotRun    bool   `json:"not_run"`
	Retryable bool   `json:"retryable"`
}

// marked reports whether the answer has the header that says yes.
func marked(resp *http.Response, header string) bool { return resp.Header.Get(header) == "true" }

// postRaw posts a body as it is written.
func postRaw(t *testing.T, server *httptest.Server, path, body string) (*http.Response, failureBody) {
	t.Helper()
	resp, err := http.Post(server.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var failure failureBody
	if err := json.Unmarshal(data, &failure); err != nil {
		t.Fatalf("%s: body %s: %v", path, data, err)
	}
	return resp, failure
}

// A request the adapter refuses itself never reached the Runner, and its
// answer says so, as the Runner's own refusals do.
func TestARequestTheAdapterRefusesIsMarkedNotRun(t *testing.T) {
	server, _ := newServer(t)
	session := "/v1/sessions/" + newSession(t, server, "echo")
	for _, tc := range []struct{ name, path, body string }{
		{"a Run without a prompt", session + "/runs", `{}`},
		{"a timeout that is too long", session + "/runs", `{"prompt":"a","timeout_ms":9223372036854775807}`},
		{"a stream with an unknown field", session + "/runs/stream", `{"prompt":"a","nope":1}`},
		{"a negative bound", session + "/compact", `{"min_tokens":-1}`},
		{"a body that is no JSON", session + "/messages", `{`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, failure := postRaw(t, server, tc.path, tc.body)
			if resp.StatusCode != http.StatusBadRequest || failure.Code != "invalid_argument" {
				t.Fatalf("answer = %d %+v, want 400 invalid_argument", resp.StatusCode, failure)
			}
			if !failure.NotRun || !marked(resp, httpapi.NotRunHeader) {
				t.Fatalf("not_run = %v, header %q; want both to say it", failure.NotRun, resp.Header.Get(httpapi.NotRunHeader))
			}
		})
	}
}

// Every route that reads a body takes one JSON value and refuses what follows.
func TestABodyIsOneValueOnEveryRoute(t *testing.T) {
	server, _ := newServer(t)
	session := "/v1/sessions/" + newSession(t, server, "echo")
	for _, path := range []string{"/runs", "/messages", "/notices", "/compact"} {
		resp, failure := postRaw(t, server, session+path, `{}{"text":"second"}`)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(failure.Message, "after the JSON value") {
			t.Errorf("%s with two values = %d %+v, want 400 for the data after the first", path, resp.StatusCode, failure)
		}
	}
	resp, _ := postRaw(t, server, session+"/notices", `{"kind":"k","text":"a"}{"kind":"k","text":"b"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("two notices in one body = %d, want 400", resp.StatusCode)
	}
}

// overtakenStore answers the write that ends a Run as if another writer had
// written first.
type overtakenStore struct{ testkit.StoreParts }

func (s overtakenStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	for _, entry := range entries {
		if entry.Kind == core.EventKindRunEnded {
			return store.ErrConflict
		}
	}
	return s.StoreParts.Append(ctx, id, after, entries, h)
}

// A Run whose result was not kept says so in one voice: the status, the code
// and the message agree, and the header says what the body says.
func TestARunThatWasNotKeptAnswersInOneVoice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		store   store.Store
		status  int
		code    string
		message string
	}{
		{"another writer took the Session", testkit.AsStore(overtakenStore{testkit.PartsOf(testkit.MemStore())}), http.StatusConflict, "conflict", "another writer"},
		{"the store failed", testkit.AsStore(&failingSaveStore{StoreParts: testkit.PartsOf(testkit.MemStore()), failFinal: true}), http.StatusInternalServerError, "store_failure", "Internal Server Error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner, err := host.New(workload.WithAgents(host.Config{Store: tc.store}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}}}...))
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(httpapi.New(runner))
			t.Cleanup(server.Close)
			for _, route := range []struct{ path, body string }{{"/runs", `{"prompt":"hi"}`}, {"/messages", `{"text":"hi"}`}} {
				session := "/v1/sessions/" + newSession(t, server, "echo")
				resp, failure := postRaw(t, server, session+route.path, route.body)
				if resp.StatusCode != tc.status || failure.Code != tc.code || !strings.Contains(failure.Message, tc.message) {
					t.Errorf("%s = %d %+v, want %d %s with %q", route.path, resp.StatusCode, failure, tc.status, tc.code, tc.message)
				}
				if failure.NotRun || marked(resp, httpapi.NotRunHeader) {
					t.Errorf("%s says the Run did not run, and it did", route.path)
				}
				if failure.Retryable != marked(resp, httpapi.RetryableHeader) {
					t.Errorf("%s: retryable is %v in the body and %q in the header", route.path, failure.Retryable, resp.Header.Get(httpapi.RetryableHeader))
				}
			}
		})
	}
}

// headerRecorder is a transport that keeps the headers it was given and
// answers 202.
type headerRecorder struct{ got http.Header }

func (h *headerRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	h.got = r.Header.Clone()
	return &http.Response{StatusCode: http.StatusAccepted, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

// A header that belongs to the caller's own connection ends at this Instance.
func TestAForwardedRequestLeavesTheCallersConnectionHeadersBehind(t *testing.T) {
	store := testkit.MemStore()
	g := newGate()
	a := newAdvertisedInstance(t, store, "instance-a", g)
	sent := &headerRecorder{}
	b := newAdvertisedInstance(t, store, "instance-b", testkit.EchoModel{}, httpapi.WithForwarding(&http.Client{Transport: sent}, anyAddress))
	id, wait := running(t, a, g)
	defer func() { close(g.release); wait() }()

	resp, body := b.post(t, "/v1/sessions/"+id+"/messages", map[string]string{"text": "via b"},
		"Connection", "X-Hop", "X-Hop", "1", "Proxy-Authorization", "secret", "Authorization", "kept")
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("forward = %d %s, want the writer's 202", resp.StatusCode, body)
	}
	for _, name := range []string{"Connection", "X-Hop", "Proxy-Authorization"} {
		if got := sent.got.Get(name); got != "" {
			t.Errorf("the writer was sent %s: %q, which belongs to the caller's connection", name, got)
		}
	}
	if sent.got.Get("Authorization") != "kept" {
		t.Error("the caller's Authorization did not reach the writer")
	}
}

// wrapped is a middleware's writer: it hides the Flusher and can be unwrapped.
type wrapped struct{ http.ResponseWriter }

func (w wrapped) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Both streams ask a proxy not to hold them back, and flush through the writer
// of a middleware.
func TestStreamsAreNotHeldBack(t *testing.T) {
	_, runner := newServer(t)
	s, err := runner.CreateSession(t.Context(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	soon, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	for name, r := range map[string]*http.Request{
		"the Run's stream":     httptest.NewRequest(http.MethodPost, "/v1/sessions/"+s.ID+"/runs/stream", strings.NewReader(`{"prompt":"hi"}`)),
		"the Session's stream": httptest.NewRequest(http.MethodGet, "/v1/sessions/"+s.ID+"/stream", http.NoBody).WithContext(soon),
	} {
		rec := httptest.NewRecorder()
		httpapi.New(runner).ServeHTTP(wrapped{rec}, r)
		if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
			t.Errorf("%s has X-Accel-Buffering %q, want no", name, got)
		}
		if !rec.Flushed {
			t.Errorf("%s was never flushed", name)
		}
	}
}
