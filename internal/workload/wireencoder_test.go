package workload_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// wireEncoder encodes requests with a wire.Client, as it would send them.
type wireEncoder struct {
	api  wireName
	mu   sync.Mutex
	last map[string]any
	key  string
	send func(models.ModelRequest)
}

// wireName is the name of a wire API as the fake model endpoint spells it.
type wireName string

const (
	apiAnthropic wireName = wiretest.APIAnthropic
	apiResponses wireName = wiretest.APIResponses
	apiChat      wireName = wiretest.APIChat
	apiGemini    wireName = wiretest.APIGemini
)

// wireKind is a wire API with the model that speaks it: the facts are what a
// provider's rules used to be.
type wireKind struct {
	api   wireName
	wire  wire.API
	path  string
	model models.ModelConfig
}

var wireKinds = []wireKind{
	{apiAnthropic, wire.AnthropicMessages{}, "/v1/messages", models.ModelConfig{Name: "claude-sonnet-5-5", Facts: models.ModelFacts{
		Window: models.WindowUnknown(), CacheRetention: time.Hour, RoundReasoning: true, ThinkingBinding: true}}},
	{apiResponses, wire.Responses{}, "/v1/responses", models.ModelConfig{Name: "gpt-6.1-sol", Facts: models.ModelFacts{
		Window: models.WindowUnknown(), CacheRetention: 30 * time.Minute, RoundReasoning: true}}},
	{apiChat, wire.ChatCompletions{CacheKeyField: "prompt_cache_key"}, "/v1/chat/completions", models.ModelConfig{Name: "deepseek-reasoner", Facts: models.ModelFacts{
		Window: models.WindowUnknown()}}},
	{apiGemini, wire.Gemini{}, "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", models.ModelConfig{Name: "gemini-2.5-flash", Facts: models.ModelFacts{
		Window: models.WindowUnknown()}}},
}

func newWireEncoder(t *testing.T, kind wireKind) *wireEncoder {
	t.Helper()
	e := &wireEncoder{api: kind.api}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		e.mu.Lock()
		e.last, e.key = body, r.Header.Get("X-Cache-Key")
		e.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
	}))
	t.Cleanup(server.Close)
	client, err := wire.New(kind.wire, wire.Connection{Endpoint: server.URL + kind.path, APIKey: "k", CacheKeyHeader: "X-Cache-Key"}, kind.model)
	if err != nil {
		t.Fatal(err)
	}
	e.send = func(request models.ModelRequest) {
		stream, err := client.Stream(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		_ = stream.Close()
	}
	return e
}

// wireRequest is one encoded request.
type wireRequest struct {
	body        map[string]any
	cacheKey    string
	instruction string
	// instructionMarked says the instruction carries a cache_control mark.
	instructionMarked bool
	tools             []string
	// toolMarks are the indexes of the tools with a cache_control mark.
	toolMarks []int
	elements  []string
	// marks are the indexes of the elements with a cache_control mark.
	marks []int
}

func (e *wireEncoder) encode(t *testing.T, request models.ModelRequest) wireRequest {
	t.Helper()
	e.send(request)
	e.mu.Lock()
	defer e.mu.Unlock()
	body := e.last
	w := wireRequest{body: body, cacheKey: e.key}
	switch e.api {
	case apiResponses:
		w.readResponses(t, body)
	case apiChat:
		w.readChat(t, body)
	case apiGemini:
		w.readGemini(t, body)
	default:
		w.readAnthropic(t, body)
	}
	tools := sliceField(body["tools"])
	if e.api == apiGemini && len(tools) > 0 {
		if wrapper, _ := tools[0].(map[string]any); wrapper != nil {
			tools = sliceField(wrapper["functionDeclarations"])
		}
	}
	w.addTools(t, tools)
	return w
}

// add appends an element of the conversation, and notes whether it is marked.
func (w *wireRequest) add(t *testing.T, v any) {
	t.Helper()
	isMarked := marked(v)
	b, err := json.Marshal(stripCacheControl(v))
	if err != nil {
		t.Fatal(err)
	}
	w.elements = append(w.elements, string(b))
	if isMarked {
		w.marks = append(w.marks, len(w.elements)-1)
	}
}

func (w *wireRequest) readResponses(t *testing.T, body map[string]any) {
	t.Helper()
	w.instruction, _ = body["instructions"].(string)
	items, _ := body["input"].([]any)
	for _, item := range items {
		w.add(t, item)
	}
}

func (w *wireRequest) readChat(t *testing.T, body map[string]any) {
	t.Helper()
	messages, _ := body["messages"].([]any)
	for i, m := range messages {
		if message, _ := m.(map[string]any); i == 0 && message["role"] == "system" {
			w.instruction, _ = message["content"].(string)
			continue
		}
		w.add(t, m)
	}
}

func (w *wireRequest) readGemini(t *testing.T, body map[string]any) {
	t.Helper()
	if sys, _ := body["systemInstruction"].(map[string]any); sys != nil {
		var texts []string
		for _, p := range sliceField(sys["parts"]) {
			if part, _ := p.(map[string]any); part != nil {
				if text, _ := part["text"].(string); text != "" {
					texts = append(texts, text)
				}
			}
		}
		w.instruction = strings.Join(texts, "\n")
	}
	for _, c := range sliceField(body["contents"]) {
		content, _ := c.(map[string]any)
		for _, part := range sliceField(content["parts"]) {
			w.add(t, map[string]any{"role": content["role"], "part": part})
		}
	}
}

func (w *wireRequest) readAnthropic(t *testing.T, body map[string]any) {
	t.Helper()
	system, _ := body["system"].([]any)
	var texts []string
	for _, block := range system {
		b, _ := block.(map[string]any)
		text, _ := b["text"].(string)
		texts = append(texts, text)
		w.instructionMarked = marked(block)
	}
	w.instruction = strings.Join(texts, "\n")
	messages, _ := body["messages"].([]any)
	for _, m := range messages {
		message, _ := m.(map[string]any)
		blocks, _ := message["content"].([]any)
		for _, block := range blocks {
			// The mark belongs to the block, the role to the message.
			var mark any
			if b, ok := block.(map[string]any); ok {
				mark = b["cache_control"]
			}
			w.add(t, map[string]any{"role": message["role"], "block": block, "cache_control": mark})
		}
	}
}

func (w *wireRequest) addTools(t *testing.T, tools []any) {
	t.Helper()
	for i, tool := range tools {
		isMarked := marked(tool)
		b, err := json.Marshal(stripCacheControl(tool))
		if err != nil {
			t.Fatal(err)
		}
		w.tools = append(w.tools, string(b))
		if isMarked {
			w.toolMarks = append(w.toolMarks, i)
		}
	}
}

func sliceField(v any) []any {
	out, _ := v.([]any)
	return out
}

func marked(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	c, ok := m["cache_control"]
	return ok && c != nil
}

// blocks counts the elements of the first n Messages of a request on their own.
// An element is a content block (Anthropic) or an item (the others), so the
// count does not depend on how the wire API joins neighbouring Messages.
func (e *wireEncoder) blocks(t *testing.T, request models.ModelRequest, n int) int {
	t.Helper()
	if n == 0 {
		return 0
	}
	request.Messages = request.Messages[:n]
	return len(e.encode(t, request).elements)
}
