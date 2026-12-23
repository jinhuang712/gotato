package wireplay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// The catalog and the fake server name the four wire APIs alike. Neither
// imports the other, since the server keeps what the client says out of its
// own.
func TestTheWiresHaveOneNameEach(t *testing.T) {
	for named, played := range map[catalog.Wire]string{
		catalog.WireAnthropicMessages: wiretest.APIAnthropic,
		catalog.WireResponses:         wiretest.APIResponses,
		catalog.WireChatCompletions:   wiretest.APIChat,
		catalog.WireGemini:            wiretest.APIGemini,
	} {
		if string(named) != played {
			t.Errorf("the catalog says %q and the fake server %q", named, played)
		}
	}
}

// account is the provider p of the facts in JSON, with a key.
func account(t *testing.T, key, facts string) provider.Account {
	t.Helper()
	var p catalog.Provider
	if err := json.Unmarshal([]byte(facts), &p); err != nil {
		t.Fatal(err)
	}
	return provider.NewAccount("p", p, key)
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
		{"google-gemini", "/v1beta/models", "generationConfig.maxOutputTokens", `, "output": 64000`, float64(64000)},
		{"google-gemini", "/v1beta/models", "generationConfig.maxOutputTokens", "", nil},
	}
	for _, c := range cases {
		t.Run(c.wire+c.output, func(t *testing.T) {
			s := &seen{}
			server := httptest.NewServer(http.HandlerFunc(s.serve))
			defer server.Close()
			p := account(t, "k", `{"wire": "`+c.wire+`", "endpoint": "`+server.URL+c.path+
				`", "models": {"m-1": {"window": 100000`+c.output+`}}}`)
			m, err := provider.New([]provider.Account{p}, "p/m-1", "")
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			ctx := context.Background()
			session, err := core.NewSession(ctx, core.WithModel(m))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(ctx) }()
			if _, err := session.Prompt(ctx, models.UserMessage("hi")); err == nil {
				t.Fatal("the refused request is no error")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if got := bodyField(s.body, c.field); got != c.want {
				t.Errorf("%s = %v, want %v", c.field, got, c.want)
			}
		})
	}
}

func bodyField(body map[string]any, path string) any {
	var cur any = body
	for part := range strings.SplitSeq(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}
