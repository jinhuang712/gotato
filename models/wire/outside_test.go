package wire_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// This file is written as a team outside Gotato writes a wire API: in a
// package of its own, with the exported names of models and wire alone. It
// imports nothing under models/internal and no test helper of the package
// wire, so it stops compiling when a wire API needs a name that is not
// exported.

// wordsWire is a wire API no provider speaks. A request is a JSON object of
// the model's name and the last user text, with the key in the header
// X-Token. A reply is a stream of "word" events, each with a piece of text as
// a JSON string, ended by an "end" event with the tokens used, or by a "fail"
// event with the provider's words.
type wordsWire struct {
	// Field names the body field of the user text. It must be set.
	Field string
}

// Validate is the check wire.New runs once.
func (w wordsWire) Validate() error {
	if w.Field == "" {
		return errors.New("wordsWire: Field is required")
	}
	return nil
}

// Encode implements wire.API.
func (w wordsWire) Encode(call wire.Call) (*wire.Request, error) {
	text := ""
	for _, message := range call.Request.Messages {
		if message.Role == models.RoleUser {
			text = models.TextOf(message)
		}
	}
	body, err := json.Marshal(map[string]string{"model": call.Model.Name, w.Field: text})
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("X-Token", call.APIKey)
	return &wire.Request{
		Body:       body,
		Header:     header,
		NewDecoder: func() wire.Decoder { return &wordsDecoder{} },
	}, nil
}

// wordsDecoder reads one reply of wordsWire.
type wordsDecoder struct{}

// Decode implements wire.Decoder.
func (*wordsDecoder) Decode(event wire.SSEEvent) ([]models.ModelEvent, bool, error) {
	switch event.Name {
	case "word":
		var text string
		if err := json.Unmarshal([]byte(event.Data), &text); err != nil {
			return nil, false, fmt.Errorf("wordsWire: word event %q: %w", event.Data, err)
		}
		return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: text}}, false, nil
	case "end":
		var usage models.Usage
		if _, err := fmt.Sscanf(event.Data, "%d %d", &usage.InputTokens, &usage.OutputTokens); err != nil {
			return nil, false, fmt.Errorf("wordsWire: end event %q: %w", event.Data, err)
		}
		usage.TotalTokens = usage.InputTokens + usage.OutputTokens
		return []models.ModelEvent{{Kind: models.ModelEventKindDone, Usage: usage, StopReason: models.StopReasonEndTurn}}, true, nil
	case "fail":
		return nil, false, wire.Failure{Message: event.Data}
	}
	// The body ended between events with no "end": the reply was cut off.
	return nil, false, nil
}

// wordsProvider is a server that speaks wordsWire. It answers each request
// with the next of replies, and records what arrived.
type wordsProvider struct {
	mu      sync.Mutex
	replies []func(http.ResponseWriter)
	bodies  []string
	headers []http.Header
}

func (p *wordsProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	p.bodies = append(p.bodies, string(body))
	p.headers = append(p.headers, r.Header.Clone())
	var reply func(http.ResponseWriter)
	if len(p.replies) > 0 {
		reply, p.replies = p.replies[0], p.replies[1:]
	}
	p.mu.Unlock()
	if reply == nil {
		http.Error(w, "no reply left", http.StatusTeapot)
		return
	}
	reply(w)
}

func (p *wordsProvider) received() ([]string, []http.Header) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.bodies...), append([]http.Header(nil), p.headers...)
}

// stream answers with the events as Server-Sent Events, each a name and its
// data.
func stream(events ...[2]string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range events {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event[0], event[1])
		}
	}
}

// refuse answers with a status and the provider's words.
func refuse(status int, message string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { http.Error(w, message, status) }
}

// wordsClient returns a Client of wordsWire at a provider that answers with
// replies.
func wordsClient(t *testing.T, replies ...func(http.ResponseWriter)) (*wire.Client, *wordsProvider) {
	t.Helper()
	provider := &wordsProvider{replies: replies}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	client, err := wire.New(wordsWire{Field: "prompt"}, wire.Connection{
		Endpoint: server.URL + "/words",
		APIKey:   "the-key",
		Headers:  map[string]string{"X-Team": "billing"},
	}, models.ModelConfig{
		Name:  "a-model",
		Facts: models.ModelFacts{Window: models.WindowTokens(1000)},
	}, wire.WithRetry(wire.Retry{Max: 2, Backoff: time.Millisecond, MaxWait: 10 * time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	return client, provider
}

// ask sends one user text and reads the reply to its end, as a program with
// no Session does: when the Client says it sends the request again, the
// program drops what it received, since the new reply is the whole reply.
func ask(model models.Model, text string) (models.Message, error) {
	reply := models.NewReplyBuilder(models.Message{}, 0)
	ctx := models.WithModelRetryReporter(context.Background(), func(models.ModelRetry) {
		reply = models.NewReplyBuilder(models.Message{}, 0)
	})
	replies, err := model.Stream(ctx, models.ModelRequest{Messages: []models.Message{models.UserMessage(text)}})
	if err != nil {
		return models.Message{}, err
	}
	defer func() { _ = replies.Close() }()
	for !reply.Done() {
		event, err := replies.Recv(ctx)
		if err != nil {
			return reply.Message(), err
		}
		if err := reply.Add(event); err != nil {
			return reply.Message(), err
		}
	}
	return reply.Message(), nil
}

// A wire API written outside the package is a Model: the Client sends what it
// encodes with the Connection's key and headers, and its reply comes out as
// one Message.
func TestAWireWrittenOutsideThePackageIsAModel(t *testing.T) {
	client, provider := wordsClient(t, stream([2]string{"word", `"Hello, "`}, [2]string{"word", `"world."`}, [2]string{"end", "3 2"}))
	message, err := ask(client, "greet me")
	if err != nil {
		t.Fatal(err)
	}
	if text := models.TextOf(message); text != "Hello, world." || message.StopReason != models.StopReasonEndTurn || message.Usage.TotalTokens != 5 {
		t.Errorf("the reply = %q, stop %q, usage %+v", text, message.StopReason, message.Usage)
	}
	bodies, headers := provider.received()
	if len(bodies) != 1 || bodies[0] != `{"model":"a-model","prompt":"greet me"}` {
		t.Fatalf("the provider received %q", bodies)
	}
	if got := headers[0]; got.Get("X-Token") != "the-key" || got.Get("X-Team") != "billing" {
		t.Errorf("the request's headers = %v, want the wire's key and the Connection's header", got)
	}
}

// The Retry and the Classifier serve a wire written outside the package as
// they are: a refusal that may pass and a reply cut off are each sent again.
func TestAWireWrittenOutsideThePackageIsSentAgain(t *testing.T) {
	client, provider := wordsClient(t,
		refuse(http.StatusServiceUnavailable, "overloaded"),
		stream([2]string{"word", `"Hel"`}),
		stream([2]string{"word", `"Hello."`}, [2]string{"end", "3 1"}),
	)
	message, err := ask(client, "greet me")
	if err != nil {
		t.Fatal(err)
	}
	if text := models.TextOf(message); text != "Hello." {
		t.Errorf("the reply = %q, want the text of the last attempt alone", text)
	}
	if bodies, _ := provider.received(); len(bodies) != 3 || bodies[0] != bodies[2] {
		t.Errorf("the provider received %q, want the same request 3 times", bodies)
	}
}

// A failure the decoder of such a wire reads from its stream is classified
// by the Client: one that says the request was too long is an overflow with
// its limit, which a Session answers by compacting.
func TestAFailureOfAWireWrittenOutsideThePackageIsClassified(t *testing.T) {
	client, _ := wordsClient(t, stream([2]string{"fail", "prompt is too long: 210000 tokens > 200000 maximum"}))
	_, err := ask(client, "greet me")
	var failed *wire.Error
	if !errors.As(err, &failed) {
		t.Fatalf("the error = %v (%T), want a *wire.Error", err, err)
	}
	if !failed.ContextOverflow() || failed.ContextLimit() != 200000 || failed.Retryable() {
		t.Errorf("the error = %+v: overflow %t, limit %d, retryable %t", failed, failed.ContextOverflow(), failed.ContextLimit(), failed.Retryable())
	}
	if !strings.Contains(failed.Public(), "prompt is too long") {
		t.Errorf("the public text = %q, want the provider's words", failed.Public())
	}
}

// New runs the Validate of a wire written outside the package, so a mistake
// in its settings is refused before the first call.
func TestNewChecksAWireWrittenOutsideThePackage(t *testing.T) {
	_, err := wire.New(wordsWire{}, wire.Connection{Endpoint: "https://llm.example.com/words"}, models.ModelConfig{
		Name:  "a-model",
		Facts: models.ModelFacts{Window: models.WindowUnknown()},
	})
	if err == nil || !strings.Contains(err.Error(), "Field is required") {
		t.Fatalf("New = %v, want the wire's own refusal", err)
	}
}
