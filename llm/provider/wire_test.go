package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/llm/catalog"
)

// account is the provider p of the facts in JSON, with a key.
func account(t *testing.T, key, facts string) Account {
	t.Helper()
	var p catalog.Provider
	if err := json.Unmarshal([]byte(facts), &p); err != nil {
		t.Fatal(err)
	}
	return NewAccount("p", p, key)
}

// seen is the one request a fake provider got.
type seen struct {
	mu     sync.Mutex
	path   string
	header http.Header
	body   map[string]any
}

// serve records the request and refuses it, which ends the call at once.
func (s *seen) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.path, s.header = r.URL.Path, r.Header.Clone()
	_ = json.Unmarshal(raw, &s.body)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"test"}}`)
}

// Each of the three wires sends its request to the provider's endpoint, with
// the key in the wire's header, the model's name at its provider and the
// effort where the wire takes it.
func TestEachWireTalksToItsEndpoint(t *testing.T) {
	cases := []struct {
		wire, path, header, value, effortAt string
	}{
		{"anthropic-messages", "/v1/messages", "x-api-key", "k-anthropic-messages", "output_config"},
		{"openai-responses", "/v1/responses", "Authorization", "Bearer k-openai-responses", "reasoning"},
		{"openai-chat-completions", "/v1/chat/completions", "Authorization", "Bearer k-openai-chat-completions", "reasoning_effort"},
	}
	for _, c := range cases {
		t.Run(c.wire, func(t *testing.T) {
			s := &seen{}
			server := httptest.NewServer(http.HandlerFunc(s.serve))
			defer server.Close()
			p := account(t, "k-"+c.wire, `{"wire": "`+c.wire+`", "endpoint": "`+server.URL+c.path+
				`", "models": {"m-1": {"window": 1000, "efforts": ["low", "high"]}}}`)
			m, err := New([]Account{p}, "p/m-1", "high")
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if got := m.Config(); got.Name != "m-1" || got.Facts.Window != core.WindowTokens(1000) {
				t.Errorf("config = %+v", got)
			}
			stream, err := m.Stream(context.Background(), core.ModelRequest{Messages: []core.Message{core.UserMessage("hi")}, Sampling: m.Config().Sampling})
			if err == nil {
				_, err = stream.Recv(context.Background())
				_ = stream.Close()
			}
			if err == nil {
				t.Fatal("the refused request is no error")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.path != c.path || s.header.Get(c.header) != c.value || s.body["model"] != "m-1" {
				t.Errorf("request = %s %s=%q model %v", s.path, c.header, s.header.Get(c.header), s.body["model"])
			}
			if _, ok := s.body[c.effortAt]; !ok {
				t.Errorf("the body has no %s: %v", c.effortAt, s.body)
			}
		})
	}
}

// A model of a provider with no key is not built.
func TestAModelWithNoKeyIsNotBuilt(t *testing.T) {
	a := NewAccount("anthropic", catalog.Provider{Wire: catalog.WireAnthropicMessages, Endpoint: "https://api.anthropic.test/v1/messages",
		Models: map[string]catalog.Model{"a1": {Window: 1000}}}, "")
	if _, err := New([]Account{a}, "anthropic/a1", ""); err != ErrNotConnected {
		t.Errorf("New with no key = %v, want ErrNotConnected", err)
	}
}

// A reply may be as long as the catalog says the model's replies go, on
// each wire; a model with no stated length keeps each wire's own default.
func TestTheReplyLengthFollowsTheModel(t *testing.T) {
	cases := []struct {
		wire, path, field string
		output            string
		want              any
	}{
		{"anthropic-messages", "/v1/messages", "max_tokens", `, "output": 64000`, float64(64000)},
		{"anthropic-messages", "/v1/messages", "max_tokens", "", float64(8192)},
		{"openai-responses", "/v1/responses", "max_output_tokens", `, "output": 64000`, float64(64000)},
		{"openai-responses", "/v1/responses", "max_output_tokens", "", nil},
		{"openai-chat-completions", "/v1/chat/completions", "max_tokens", `, "output": 64000`, float64(64000)},
		{"openai-chat-completions", "/v1/chat/completions", "max_tokens", "", nil},
	}
	for _, c := range cases {
		t.Run(c.wire+c.output, func(t *testing.T) {
			s := &seen{}
			server := httptest.NewServer(http.HandlerFunc(s.serve))
			defer server.Close()
			p := account(t, "k", `{"wire": "`+c.wire+`", "endpoint": "`+server.URL+c.path+
				`", "models": {"m-1": {"window": 100000`+c.output+`}}}`)
			m, err := New([]Account{p}, "p/m-1", "")
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			ctx := context.Background()
			session, err := gotato.NewSession(ctx, gotato.WithModel(m))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(ctx) }()
			if _, err := session.Prompt(ctx, core.UserMessage("hi")); err == nil {
				t.Fatal("the refused request is no error")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if got := s.body[c.field]; got != c.want {
				t.Errorf("%s = %v, want %v", c.field, got, c.want)
			}
		})
	}
}
