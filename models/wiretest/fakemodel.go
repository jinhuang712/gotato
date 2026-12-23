// Package wiretest is a test-only server that speaks the four wire APIs a
// Gotato model bridge (package wire) adapts to, and plays each provider's
// quirks on demand.
//
//	POST /v1/messages                                   Anthropic Messages, streamed as SSE
//	POST /v1/responses                                  OpenAI Responses, streamed as SSE
//	POST /v1/chat/completions                           OpenAI Chat Completions, streamed as SSE
//	POST /v1beta/models/{model}:streamGenerateContent   Google Gemini REST API, streamed as SSE with ?alt=sse
//
// It imports nothing of Gotato and is built from the providers' public wire
// formats, so a test that points a Gotato model client at it checks the client
// against the format and not against its own decoder. Use it from a test with
// httptest.NewServer(wiretest.New()), or serve it on a port with
// models/wiretest/cmd/fakemodel.
//
// # The model
//
// The model answers deterministically from the request. It echoes the last
// user text ("fake: <text>"). When that text is "use-tool" and the request
// has a tool, it calls the first tool, passing "from-tool" for the first
// string property of the tool's schema; after the Tool Result it answers
// "tool said: <result>".
//
// # Quirks
//
// A quirk is switched on by a directive in the last user text, such as
// [quirk:overflow]. Directives are removed from the text the model echoes. A
// directive the fake does not know is a 400, so a typo fails loudly.
//
//	overflow[=once]            refuse the request as too long, before any
//	                           output, in the provider's own words and status
//	overflow-midstream[=flags] stream some of the reply, then say the context
//	                           window ran out: Anthropic stops with
//	                           model_context_window_exceeded, OpenAI sends an
//	                           error event (flag "failed": Responses sends
//	                           response.failed instead)
//	cut-after-text             close the connection after some text, the first
//	                           time only, then answer normally
//	cut-in-args                the same, in the middle of a tool call's
//	                           arguments
//	cached=N                   report N cached input tokens, in the provider's
//	                           own usage field
//	reasoning                  stream reasoning with its signature or
//	                           encrypted content, and refuse a request that
//	                           does not replay it as the provider does
//	delay=D                    wait D (a Go duration) before the reply, and
//	                           stop when the client goes away
//
// Without a directive the fake also refuses as the provider does a request
// whose estimated size (one token per four bytes of the body) is past its
// window (WithWindow), a request whose max output tokens are past its limit
// (WithMaxOutput, a refusal that is not an overflow), a malformed tool loop,
// and, for Anthropic, a mid-conversation system message that breaks its
// placement rules.
//
// # Recording
//
// Every request is recorded: method, path, headers, the body as sent and as
// decoded, the quirks it carried, and the positions of any system or
// developer messages in the middle of the conversation.
package wiretest

import (
	"io"
	"net/http"
	"strings"
	"sync"
)

// The four wire APIs, named as Gotato's model bridge names them.
const (
	APIAnthropic = "anthropic-messages"
	APIResponses = "openai-responses"
	APIChat      = "openai-chat-completions"
	APIGemini    = "google-gemini"
)

const (
	defaultWindow    = 200_000
	defaultMaxOutput = 64_000
)

// Option configures a Server.
type Option func(*Server)

// WithWindow sets the model's context window in tokens, 200,000 by default.
// A request whose estimated size is past it is refused as too long.
func WithWindow(tokens int) Option { return func(g *Server) { g.window = tokens } }

// WithMaxOutput sets the most output tokens a request may ask for, 64,000 by
// default. A request past it is refused, and the refusal is not an overflow.
func WithMaxOutput(tokens int) Option { return func(g *Server) { g.maxOutput = tokens } }

// Request is one request the Server received.
type Request struct {
	// API is APIAnthropic, APIResponses, APIChat or APIGemini.
	API    string
	Method string
	Path   string
	Header http.Header
	// Body is the request body as it arrived.
	Body []byte
	// JSON is Body decoded, or nil when it was not a JSON object.
	JSON map[string]any
	// Quirks are the quirks the request carried, by name, with their value.
	Quirks map[string]string
	// UserText is the last user text with its directives removed.
	UserText string
	// MidSystem holds the positions, in the messages (or input items) of
	// the request, of each system or developer message that follows a
	// message of another role.
	MidSystem []int
	// Status is the HTTP status the Server answered.
	Status int
	// Outcome is "ok", "refused", "overflow-midstream", "cut" or "error".
	Outcome string
}

// Server is an http.Handler that plays the four wire APIs.
type Server struct {
	window, maxOutput int

	mu       sync.Mutex
	requests []*Request
	// met holds the quirks that play once and have, by conversation.
	met map[string]bool
}

// New returns a Server.
func New(opts ...Option) *Server {
	g := &Server{window: defaultWindow, maxOutput: defaultMaxOutput, met: map[string]bool{}}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// Requests returns a copy of every request received, oldest first.
func (g *Server) Requests() []Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]Request, len(g.requests))
	for i, r := range g.requests {
		out[i] = *r
	}
	return out
}

// Reset forgets the recorded requests and which quirks have played.
func (g *Server) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = nil
	g.met = map[string]bool{}
}

// ServeHTTP implements http.Handler.
func (g *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	wire := wireAt(r)
	if wire == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": "fakemodel: no such endpoint " + r.URL.Path, "type": "invalid_request_error"}})
		return
	}
	// A body that cannot be read to its end is refused as the JSON it is not.
	body, _ := io.ReadAll(r.Body)
	x := g.begin(wire, w, r, body)
	defer x.settle()
	if e := x.accept(); e != nil {
		x.refuse(e)
		return
	}
	if tokens := x.tokens(); tokens > g.window {
		x.refuseTooLong(tokens)
	} else {
		x.reply(tokens)
	}
}

// wireAt is the wire API served at a request's path, or nil.
func wireAt(r *http.Request) wire {
	switch r.URL.Path {
	case "/v1/messages":
		return &anthropicWire{}
	case "/v1/responses":
		return &responsesWire{}
	case "/v1/chat/completions":
		return &chatWire{}
	}
	if model, ok := geminiRouteModel(r.URL.Path); ok {
		return &geminiWire{model: model, sse: r.URL.Query().Get("alt") == "sse"}
	}
	return nil
}

// geminiRouteModel is the model a Gemini path names, and whether it is one.
func geminiRouteModel(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/v1beta/models/")
	model, streams := strings.CutSuffix(rest, ":streamGenerateContent")
	return model, ok && streams && model != "" && !strings.Contains(model, "/")
}
