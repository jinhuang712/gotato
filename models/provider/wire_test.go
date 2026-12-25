package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wire"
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

// sent is the one request a provider got.
type sent struct {
	path   string
	header http.Header
	body   map[string]any
}

// field is the value of the body at a path of names joined by dots, or nil.
func (s sent) field(path string) any {
	var value any = s.body
	for name := range strings.SplitSeq(path, ".") {
		object, _ := value.(map[string]any)
		value = object[name]
	}
	return value
}

// ask calls the model m-1 of the provider id with one prompt and the model's
// own Sampling, as a Session does, and returns the model and the request the
// provider got. The provider serves p at the path of p.Endpoint, and refuses
// the request, which ends the call at once.
func ask(t *testing.T, id string, p catalog.Provider, key, effort string) (models.Model, sent) {
	t.Helper()
	got := make(chan sent, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := sent{path: r.URL.Path, header: r.Header.Clone()}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request.body)
		got <- request
		http.Error(w, `{"error":{"type":"invalid_request_error","message":"test"}}`, http.StatusBadRequest)
	}))
	defer server.Close()
	p.Endpoint = server.URL + p.Endpoint
	model, err := New([]Account{NewAccount(id, p, key)}, id+"/m-1", effort)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	request := models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, Sampling: model.Config().Sampling}
	if stream, err := model.Stream(context.Background(), request); err == nil {
		_ = stream.Close()
		t.Fatal("the refused request is no error")
	}
	return model, <-got
}

// Each of the four wires sends its request to the provider's endpoint, with
// the key in the wire's header, the model's name at its provider and the
// effort where the wire takes it.
func TestEachWireTalksToItsEndpoint(t *testing.T) {
	for _, c := range []struct {
		wire             catalog.Wire
		endpoint, path   string
		header, value    string
		effortAt         string
		modelIsInThePath bool
	}{
		{catalog.WireAnthropicMessages, "/v1/messages", "/v1/messages", "x-api-key", "k-1", "output_config", false},
		{catalog.WireResponses, "/v1/responses", "/v1/responses", "Authorization", "Bearer k-1", "reasoning", false},
		{catalog.WireChatCompletions, "/v1/chat/completions", "/v1/chat/completions", "Authorization", "Bearer k-1", "reasoning_effort", false},
		{catalog.WireGemini, "/v1beta/models", "/v1beta/models/m-1:streamGenerateContent", "x-goog-api-key", "k-1", "generationConfig", true},
	} {
		t.Run(string(c.wire), func(t *testing.T) {
			model, request := ask(t, "p", catalog.Provider{Wire: c.wire, Endpoint: c.endpoint,
				Models: map[string]catalog.Model{"m-1": {Window: 1000, Efforts: []string{"low", "high"}}}}, "k-1", "high")
			if got := model.Config(); got.Name != "m-1" || got.Facts.Window != models.WindowTokens(1000) {
				t.Errorf("config = %+v", got)
			}
			if request.path != c.path || request.header.Get(c.header) != c.value || (!c.modelIsInThePath && request.body["model"] != "m-1") {
				t.Errorf("request = %s %s=%q model %v", request.path, c.header, request.header.Get(c.header), request.body["model"])
			}
			if request.field(c.effortAt) == nil {
				t.Errorf("the body has no %s: %v", c.effortAt, request.body)
			}
		})
	}
}

// A reply may be as long as the catalog says the model's replies go, on
// each wire; a model with no stated length keeps each wire's own default. A
// length that is the whole window leaves no room for a prompt, so it is sent only
// where the API asks for one.
func TestTheReplyLengthFollowsTheModel(t *testing.T) {
	const output, window = 64_000, 100_000
	for _, c := range []struct {
		wire            catalog.Wire
		endpoint, field string
		unstated        any
	}{
		{catalog.WireAnthropicMessages, "/v1/messages", "max_tokens", float64(8192)},
		{catalog.WireResponses, "/v1/responses", "max_output_tokens", nil},
		{catalog.WireChatCompletions, "/v1/chat/completions", "max_tokens", nil},
		{catalog.WireGemini, "/v1beta/models", "generationConfig.maxOutputTokens", nil},
	} {
		t.Run(string(c.wire), func(t *testing.T) {
			whole := c.unstated
			if c.wire == catalog.WireAnthropicMessages {
				whole = float64(window)
			}
			for stated, want := range map[int]any{output: float64(output), 0: c.unstated, window: whole} {
				_, request := ask(t, "p", catalog.Provider{Wire: c.wire, Endpoint: c.endpoint,
					Models: map[string]catalog.Model{"m-1": {Window: window, Output: stated}}}, "k", "")
				if got := request.field(c.field); got != want {
					t.Errorf("an output of %d: %s = %v, want %v", stated, c.field, got, want)
				}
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
		_, request := ask(t, id, catalog.Provider{Wire: catalog.WireResponses, Endpoint: "/v1/responses",
			Models: map[string]catalog.Model{"m-1": {Window: 1000, Output: 500}}}, "access-1", "")
		capped := request.field("max_output_tokens") != nil
		if request.header.Get("Authorization") != "Bearer access-1" || capped != (id != ChatGPT) {
			t.Errorf("%s: Authorization %q, max_output_tokens sent %v", id, request.header.Get("Authorization"), capped)
		}
	}
}

// Anthropic itself is asked to drop reasoning it would refuse. Another provider
// of a model that binds its reasoning may refuse the question, so it is sent a
// request that does not hold it.
func TestOnlyAnthropicIsAskedToDropReasoning(t *testing.T) {
	for _, id := range []string{anthropic, "proxy"} {
		_, request := ask(t, id, catalog.Provider{Wire: catalog.WireAnthropicMessages, Endpoint: "/v1/messages",
			Models: map[string]catalog.Model{"m-1": {Window: 1000, ThinkingBinding: true}}}, "k", "")
		asked := request.field("thinking.block_binding") != nil
		if beta := request.header.Get("anthropic-beta") != ""; asked != (id == anthropic) || beta != asked {
			t.Errorf("%s: asked to drop reasoning %v, a beta header sent %v", id, asked, beta)
		}
	}
}

// The options of New reach the wire: a program that turns the retries off gets
// the first refusal.
func TestNewTakesTheOptionsOfTheWire(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "0")
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	p := catalog.Provider{Wire: catalog.WireChatCompletions, Endpoint: server.URL, Models: map[string]catalog.Model{"m": {Window: 100000}}}
	model, err := New([]Account{NewAccount("p", p, "key")}, "p/m", "", wire.WithRetry(wire.Retry{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Stream(t.Context(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}}); err == nil || calls.Load() != 1 {
		t.Errorf("%d requests and the error %v, want one that was refused", calls.Load(), err)
	}
}
