package wireplay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// The calls of the core that a Session makes and the tests here make as it
// does: the layout of a request, and a notice Message.
var (
	assembleRequest = hostlink.AssembleRequest.(func(core.ModelContext, []models.ToolSpec) (models.ModelRequest, string))
	newNotice       = hostlink.NewNotice.(func(models.NoticeSource, string, string) models.Message)
)

// API names a wire in the tests, so a table can be keyed by it.
type API string

const (
	APIChatCompletions   API = "chat"
	APIResponses         API = "responses"
	APIAnthropicMessages API = "anthropic"
	APIGemini            API = "gemini"
)

var wireAPIs = []API{APIChatCompletions, APIResponses, APIAnthropicMessages, APIGemini}

// wireOf is the shipped wire value for an API name, with its default settings.
func wireOf(api API) wire.API {
	switch api {
	case APIResponses:
		return wire.Responses{}
	case APIAnthropicMessages:
		return wire.AnthropicMessages{}
	case APIGemini:
		return wire.Gemini{}
	}
	return wire.ChatCompletions{}
}

// modelOf is a model named "m" with a stated window and the given facts.
func modelOf(facts models.ModelFacts) models.ModelConfig {
	if !facts.Window.Stated() {
		facts.Window = models.WindowTokens(200_000)
	}
	return models.ModelConfig{Name: "m", Facts: facts}
}

// endpointPaths are the paths the fake model endpoint serves each wire on.
var endpointPaths = map[API]string{
	APIChatCompletions:   "/v1/chat/completions",
	APIResponses:         "/v1/responses",
	APIAnthropicMessages: "/v1/messages",
	APIGemini:            "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse",
}

// newClientFor builds a Client for a wire over a test endpoint, with a key and
// a short retry backoff unless opts say otherwise.
func newClientFor(t *testing.T, wireAPI wire.API, endpoint string, model models.ModelConfig, opts ...wire.Option) *wire.Client {
	t.Helper()
	retry := wire.WithRetry(wire.Retry{Max: 2, Backoff: time.Millisecond, MaxWait: time.Second})
	client, err := wire.New(wireAPI, wire.Connection{Endpoint: endpoint, APIKey: "k"}, model, append([]wire.Option{retry}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// textReply scripts, per wire API, a reply that answers "ok" and stops.
var textReply = map[API][]string{
	APIChatCompletions: {
		`{"choices":[{"delta":{"content":"ok"}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`[DONE]`,
	},
	APIResponses: {
		`{"type":"response.output_text.delta","output_index":0,"delta":"ok"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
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
	{
		wiretest.APIAnthropic, wire.AnthropicMessages{},
		models.ModelConfig{Name: "claude-sonnet-5-5", Facts: models.ModelFacts{Window: models.WindowTokens(200_000), RoundReasoning: true}},
		endpointPaths[APIAnthropicMessages],
	},
	{
		wiretest.APIResponses, wire.Responses{},
		models.ModelConfig{Name: "gpt-6.1-sol", Facts: models.ModelFacts{Window: models.WindowTokens(200_000), RoundReasoning: true}},
		endpointPaths[APIResponses],
	},
	{
		wiretest.APIChat, wire.ChatCompletions{},
		models.ModelConfig{Name: "deepseek-reasoner", Facts: models.ModelFacts{Window: models.WindowTokens(200_000)}},
		endpointPaths[APIChatCompletions],
	},
	{
		wiretest.APIGemini, wire.Gemini{},
		models.ModelConfig{Name: "gemini-2.5-flash", Facts: models.ModelFacts{Window: models.WindowTokens(200_000)}},
		endpointPaths[APIGemini],
	},
}

func newFake(t *testing.T, wireAPI fakeWire) (*wiretest.Server, *wire.Client) {
	t.Helper()
	fake := wiretest.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, newClientFor(t, wireAPI.wire, server.URL+wireAPI.path, wireAPI.model)
}

func newFakeSession(t *testing.T, client *wire.Client, opts ...core.SessionOption) (*core.Session, *testkit.EventRecorder) {
	t.Helper()
	options := []core.SessionOption{core.WithModel(client), core.WithTools(testkit.DemoEchoTool())}
	session, err := core.NewSession(context.Background(), append(options, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close(context.Background()) })
	return session, testkit.RecordEvents(session)
}

type fakeWire struct {
	name  string
	wire  wire.API
	model models.ModelConfig
	path  string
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

// sentReasoning is how a reasoning Part shows in an encoded request.
func sentReasoning(api API, label string) string {
	switch api {
	case APIAnthropicMessages, APIGemini:
		return "sig-" + label
	case APIResponses:
		return "enc-" + label
	default:
		return "think-" + label
	}
}

func reply(api API, label, text string, calls ...models.ToolCall) models.Message {
	message := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{reasoningPart(api, label)}, ToolCalls: calls}
	if text != "" {
		message.Parts = append(message.Parts, models.ContentPart{Kind: models.ContentKindText, Text: text})
	}
	return message
}

func echoResult(id string) models.Message {
	return models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: models.ToolCallID(id), Status: models.ToolResultStatusOK},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "echoed"}}}
}

// twoRounds is a history in its second Round's tool loop. The first Round, a
// tool call and its answer, came before the last user Message; the second
// Round's tool call after it.
func twoRounds(api API) []models.Message {
	return []models.Message{
		models.UserMessage("q1"),
		reply(api, "r1", "", echoCall("c1")),
		echoResult("c1"),
		reply(api, "r2", "first answer"),
		models.UserMessage("q2"),
		reply(api, "r3", "", echoCall("c3")),
		echoResult("c3"),
	}
}

// encodeWith encodes messages as a Turn lays them out, with the cache
// markers and the tool a Session would send.
func encodeWith(t *testing.T, api API, facts models.ModelFacts, messages []models.Message) string {
	t.Helper()
	request, _ := assembleRequest(core.ModelContext{SystemInstructions: "sys", Messages: messages},
		[]models.ToolSpec{{ID: "echo", Name: "echo", InputSchema: []byte(`{"type":"object"}`)}})
	encoded, err := wireOf(api).Encode(wire.Call{Model: modelOf(facts), Request: request})
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded.Body)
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

// reasoningPart is a reasoning Part as each wire API keeps it: its text, and
// the provider's own artifact where the wire API has one.
func reasoningPart(api API, label string) models.ContentPart {
	part := models.ContentPart{Kind: models.ContentKindReasoning, Text: "think-" + label}
	switch api {
	case APIAnthropicMessages:
		part.Signature = []byte(`{"type":"thinking","thinking":"think-` + label + `","signature":"sig-` + label + `"}`)
	case APIResponses:
		part.Signature = []byte(`{"type":"reasoning","id":"rs_` + label + `","encrypted_content":"enc-` + label + `","summary":[]}`)
	case APIGemini:
		part.Signature = []byte(`{"gemini_thought":true,"thought":true,"text":"think-` + label + `","thoughtSignature":"sig-` + label + `"}`)
	}
	return part
}

func echoCall(id string) models.ToolCall {
	return models.ToolCall{ID: models.ToolCallID(id), ToolID: "echo", Arguments: []byte(`{}`)}
}
