package wireplay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// fakeWire is one of the four wires, as the fake server of models/wiretest
// serves it, with a model of its provider and that model's facts.
type fakeWire struct {
	name  string
	wire  wire.API
	path  string
	model string
	facts models.ModelFacts
}

var anthropicWire = fakeWire{wiretest.APIAnthropic, wire.AnthropicMessages{}, "/v1/messages", "claude-sonnet-5-5", models.ModelFacts{RoundReasoning: true}}

var chatWire = fakeWire{wiretest.APIChat, wire.ChatCompletions{}, "/v1/chat/completions", "deepseek-reasoner", models.ModelFacts{}}

// fakeWires are the four wires. The Anthropic and Responses models take back
// only the current Round's reasoning; the chat and Gemini models take all of
// it.
var fakeWires = []fakeWire{
	anthropicWire,
	{wiretest.APIResponses, wire.Responses{}, "/v1/responses", "gpt-6.1-sol", models.ModelFacts{RoundReasoning: true}},
	chatWire,
	{wiretest.APIGemini, wire.Gemini{}, "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", "gemini-2.5-flash", models.ModelFacts{}},
}

// retries is how often the clients of these tests send a request again.
const retries = 2

// clientAt is a Client at an endpoint that waits a moment before it sends a
// request again.
func clientAt(t *testing.T, w fakeWire, endpoint string) *wire.Client {
	t.Helper()
	w.facts.Window = models.WindowTokens(200_000)
	client, err := wire.New(w.wire, wire.Connection{Endpoint: endpoint, APIKey: "k"}, models.ModelConfig{Name: w.model, Facts: w.facts},
		wire.WithRetry(wire.Retry{Max: retries, Backoff: time.Millisecond, MaxWait: time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// newFake is the fake server and a Client that speaks w to it.
func newFake(t *testing.T, w fakeWire) (*wiretest.Server, *wire.Client) {
	t.Helper()
	fake := wiretest.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, clientAt(t, w, server.URL+w.path)
}

func newSession(t *testing.T, client *wire.Client, opts ...core.SessionOption) (*core.Session, *testkit.EventRecorder) {
	t.Helper()
	options := []core.SessionOption{core.WithModel(client), core.WithTools(testkit.DemoEchoTool())}
	session, err := core.NewSession(context.Background(), append(options, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close(context.Background()) })
	return session, testkit.RecordEvents(session)
}

// answeredBy is a Session whose chat model answers with answers in turn, the
// last one again and again, and the count of its requests. It plays what the
// fake server has no quirk for.
func answeredBy(t *testing.T, answers ...http.HandlerFunc) (*core.Session, *testkit.EventRecorder, *atomic.Int32) {
	t.Helper()
	client, calls := clientAnsweredBy(t, answers...)
	session, recorder := newSession(t, client)
	return session, recorder, calls
}

// clientAnsweredBy is the chat model of answeredBy, without a Session.
func clientAnsweredBy(t *testing.T, answers ...http.HandlerFunc) (*wire.Client, *atomic.Int32) {
	t.Helper()
	calls := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answers[min(int(calls.Add(1)), len(answers))-1](w, r)
	}))
	t.Cleanup(server.Close)
	return clientAt(t, chatWire, server.URL), calls
}

// refusing answers with a status and the provider's words.
func refusing(status int, words string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, words, status) }
}

// saying answers with a whole reply of text.
func saying(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		begin(w, `{"content":"`+text+`"}`)
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}
}

// cutAfter begins a reply with delta and closes the connection.
func cutAfter(delta string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		begin(w, delta)
		panic(http.ErrAbortHandler)
	}
}

// begin sends the first chunk of a chat reply.
func begin(w http.ResponseWriter, delta string) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, `data: {"choices":[{"delta":`+delta+`}]}`+"\n\n")
	_ = http.NewResponseController(w).Flush()
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
