package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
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

// Each of the four wires sends its request to the provider's endpoint, with
// the key in the wire's header, the model's name at its provider and the
// effort where the wire takes it.
func TestEachWireTalksToItsEndpoint(t *testing.T) {
	cases := []struct {
		wire, endpoint, wantPath, header, value, effortAt string
		modelInPath                                       bool
	}{
		{"anthropic-messages", "/v1/messages", "/v1/messages", "x-api-key", "k-anthropic-messages", "output_config", false},
		{"openai-responses", "/v1/responses", "/v1/responses", "Authorization", "Bearer k-openai-responses", "reasoning", false},
		{"openai-chat-completions", "/v1/chat/completions", "/v1/chat/completions", "Authorization", "Bearer k-openai-chat-completions", "reasoning_effort", false},
		{"google-gemini", "/v1beta/models", "/v1beta/models/m-1:streamGenerateContent", "x-goog-api-key", "k-google-gemini", "generationConfig", true},
	}
	for _, c := range cases {
		t.Run(c.wire, func(t *testing.T) {
			s := &seen{}
			server := httptest.NewServer(http.HandlerFunc(s.serve))
			defer server.Close()
			p := account(t, "k-"+c.wire, `{"wire": "`+c.wire+`", "endpoint": "`+server.URL+c.endpoint+
				`", "models": {"m-1": {"window": 1000, "efforts": ["low", "high"]}}}`)
			m, err := New([]Account{p}, "p/m-1", "high")
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if got := m.Config(); got.Name != "m-1" || got.Facts.Window != models.WindowTokens(1000) {
				t.Errorf("config = %+v", got)
			}
			stream, err := m.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, Sampling: m.Config().Sampling})
			if err == nil {
				_, err = stream.Recv(context.Background())
				_ = stream.Close()
			}
			if err == nil {
				t.Fatal("the refused request is no error")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.path != c.wantPath || s.header.Get(c.header) != c.value || (!c.modelInPath && s.body["model"] != "m-1") {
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

// A model of the ChatGPT provider sends its access token as a bearer key and
// takes the plan's shape: no max_output_tokens though the catalog states an
// output, while a model of another Responses provider keeps it.
func TestTheChatGPTProviderSendsThePlansShape(t *testing.T) {
	for _, id := range []string{ChatGPT, "openai"} {
		s := &seen{}
		server := httptest.NewServer(http.HandlerFunc(s.serve))
		p := NewAccount(id, catalog.Provider{Wire: catalog.WireResponses, Endpoint: server.URL + "/v1/responses",
			Models: map[string]catalog.Model{"gpt": {Window: 1000, Output: 500}}}, "access-1")
		m, err := New([]Account{p}, id+"/gpt", "")
		if err != nil {
			t.Fatal(err)
		}
		stream, err := m.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, Sampling: m.Config().Sampling})
		if err == nil {
			_, _ = stream.Recv(context.Background())
			_ = stream.Close()
		}
		server.Close()
		s.mu.Lock()
		_, capped := s.body["max_output_tokens"]
		if s.header.Get("Authorization") != "Bearer access-1" || capped != (id != ChatGPT) {
			t.Errorf("%s: Authorization %q, max_output_tokens sent %v", id, s.header.Get("Authorization"), capped)
		}
		s.mu.Unlock()
	}
}
