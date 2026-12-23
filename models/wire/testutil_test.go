package wire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

func collectEvents(t *testing.T, stream models.ModelStream) ([]models.ModelEvent, error) {
	t.Helper()
	var events []models.ModelEvent
	for {
		event, err := stream.Recv(context.Background())
		if errors.Is(err, io.EOF) {
			return events, nil
		}
		if err != nil {
			return events, err
		}
		events = append(events, event)
	}
}

// apiKind names a wire in the tests, so a table can be keyed by it.
type apiKind string

const (
	APIChatCompletions   apiKind = "chat"
	APIResponses         apiKind = "responses"
	APIAnthropicMessages apiKind = "anthropic"
	APIGemini            apiKind = "gemini"
)

var wireAPIs = []apiKind{APIChatCompletions, APIResponses, APIAnthropicMessages, APIGemini}

// wireOf is the shipped wire value for an API name, with its default settings.
func wireOf(api apiKind) API {
	switch api {
	case APIResponses:
		return Responses{}
	case APIAnthropicMessages:
		return AnthropicMessages{}
	case APIGemini:
		return Gemini{}
	}
	return ChatCompletions{}
}

// modelOf is a model named "m" with a stated window and the given facts.
func modelOf(facts models.ModelFacts) models.ModelConfig {
	if !facts.Window.Stated() {
		facts.Window = models.WindowTokens(200_000)
	}
	return models.ModelConfig{Name: "m", Facts: facts}
}

// named is modelOf under another name.
func named(name string, facts models.ModelFacts) models.ModelConfig {
	model := modelOf(facts)
	model.Name = name
	return model
}

// endpointPaths are the paths the fake model endpoint serves each wire on.
var endpointPaths = map[apiKind]string{
	APIChatCompletions:   "/v1/chat/completions",
	APIResponses:         "/v1/responses",
	APIAnthropicMessages: "/v1/messages",
	APIGemini:            "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse",
}

// quickRetry sends again up to retries times with a 1ms backoff; 0 is no retry.
func quickRetry(retries int) Retry {
	if retries == 0 {
		return Retry{}
	}
	return Retry{Max: retries, Backoff: time.Millisecond, MaxWait: time.Second}
}

// newClientFor builds a Client for a wire over a test endpoint, with a key and
// a short retry backoff unless opts say otherwise.
func newClientFor(t *testing.T, wire API, endpoint string, model models.ModelConfig, opts ...Option) *Client {
	t.Helper()
	client, err := New(wire, Connection{Endpoint: endpoint, APIKey: "k"}, model, append([]Option{WithRetry(quickRetry(2))}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// textReply scripts, per wire API, a reply that answers "ok" and stops.
var textReply = map[apiKind][]string{
	APIChatCompletions: {
		`{"choices":[{"delta":{"content":"ok"}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`[DONE]`,
	},
	APIResponses: {
		`{"type":"response.output_text.delta","output_index":0,"delta":"ok"}`,
		`{"type":"response.output_item.done","output_index":0,` +
			`"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	APIAnthropicMessages: {
		`{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	},
	APIGemini: {
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6}}`,
	},
}

func writeReply(t *testing.T, w http.ResponseWriter, lines []string) {
	t.Helper()
	w.Header().Set("Content-Type", "text/event-stream")
	for _, line := range lines {
		writeSSE(t, w, line)
	}
}

// fakeWires are the four wires as the fake model endpoint serves them. The Anthropic
// and Responses models take back only the current Round's reasoning; the chat
// and Gemini models take all of it by default.
var fakeWires = []fakeWire{
	{wiretest.APIAnthropic, AnthropicMessages{}, named("claude-sonnet-5-5", models.ModelFacts{RoundReasoning: true}), endpointPaths[APIAnthropicMessages]},
	{wiretest.APIResponses, Responses{}, named("gpt-6.1-sol", models.ModelFacts{RoundReasoning: true}), endpointPaths[APIResponses]},
	{wiretest.APIChat, ChatCompletions{}, named("deepseek-reasoner", models.ModelFacts{}), endpointPaths[APIChatCompletions]},
	{wiretest.APIGemini, Gemini{}, named("gemini-2.5-flash", models.ModelFacts{}), endpointPaths[APIGemini]},
}

func newFake(t *testing.T, wire fakeWire, opts ...wiretest.Option) (*wiretest.Server, *Client) {
	t.Helper()
	fake := wiretest.New(opts...)
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, newClientFor(t, wire.wire, server.URL+wire.path, wire.model)
}

type fakeWire struct {
	name  string
	wire  API
	model models.ModelConfig
	path  string
}

func drain(t *testing.T, stream models.ModelStream) []models.ModelEvent {
	t.Helper()
	defer func() { _ = stream.Close() }()
	var events []models.ModelEvent
	for {
		event, err := stream.Recv(context.Background())
		if err != nil {
			return events
		}
		events = append(events, event)
	}
}

// dropConnection writes a chunked SSE response head and the given raw bytes,
// then closes the TCP connection without the terminating chunk, so the client
// reads io.ErrUnexpectedEOF: what a provider or proxy resetting mid-stream
// looks like.
func dropConnection(t *testing.T, w http.ResponseWriter, raw string) {
	t.Helper()
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		t.Fatal("response writer cannot hijack")
	}
	conn, buf, err := hijacker.Hijack()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	fmt.Fprint(buf, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
	if raw != "" {
		fmt.Fprintf(buf, "%x\r\n%s\r\n", len(raw), raw)
	}
	_ = buf.Flush()
}

func textOf(events []models.ModelEvent) string {
	var b strings.Builder
	for _, e := range events {
		if e.Kind == models.ModelEventKindTextDelta {
			b.WriteString(e.Text)
		}
	}
	return b.String()
}

const roleChunk = "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"

func writeSSE(t *testing.T, w http.ResponseWriter, data string) {
	t.Helper()
	// This runs on the httptest handler goroutine, where t.Fatal is invalid.
	if _, err := w.Write([]byte("data: " + data + "\n\n")); err != nil {
		t.Errorf("write SSE: %v", err)
		return
	}
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

// textResult is the Message of a Tool call that succeeded with a text.
func textResult(id models.ToolCallID, text string) models.Message {
	return models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: id, Status: models.ToolResultStatusOK},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}}
}

func echoResult(id string) models.Message {
	return textResult(models.ToolCallID(id), "echoed")
}

func topLevel(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

// cacheControls returns every cache_control marker in an encoded request.
func cacheControls(t *testing.T, body string) []map[string]any {
	t.Helper()
	var document any
	if err := json.Unmarshal([]byte(body), &document); err != nil {
		t.Fatal(err)
	}
	var found []map[string]any
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				if marker, ok := child.(map[string]any); ok && key == "cache_control" {
					found = append(found, marker)
				}
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(document)
	return found
}

// wireEncoders encode a request as each wire does by default.
var wireEncoders = map[apiKind]func(models.ModelConfig, models.ModelRequest) ([]byte, toolNames, error){
	APIChatCompletions:   ChatCompletions{}.encodeRequest,
	APIResponses:         encodeResponsesRequest,
	APIAnthropicMessages: encodeAnthropicRequest,
	APIGemini:            encodeGeminiRequest,
}

// isTrue reports whether v, a value read from JSON, is true.
func isTrue(v any) bool {
	is, _ := v.(bool)
	return is
}
