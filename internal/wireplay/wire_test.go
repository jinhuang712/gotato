package wireplay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// tinyWire is a wire API a team could write outside the package: a made-up
// protocol whose request is {"model","prompt"} and whose reply is one SSE data
// line per piece of text, then "END". An "error" event carries a failure.
// It is here to prove that a new wire needs no edit of package wire: it is
// passed to New and reuses the Connection, the Retry, the restart after a cut
// and the Classifier as they are.
type tinyWire struct {
	// badHeader makes Encode return a header net/http would refuse.
	badHeader bool
}

func (w tinyWire) Encode(call wire.Call) (*wire.Request, error) {
	prompt := ""
	for _, message := range call.Request.Messages {
		if message.Role == models.RoleUser {
			prompt = models.TextOf(message)
		}
	}
	body, err := json.Marshal(map[string]string{"model": call.Model.Name, "prompt": prompt})
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if call.APIKey != "" {
		header.Set("X-Tiny-Key", call.APIKey)
	}
	if w.badHeader {
		header.Set("X-Tiny", "a\nb")
	}
	return &wire.Request{Body: body, Header: header, NewDecoder: func() wire.Decoder { return &tinyDecoder{} }}, nil
}

type tinyDecoder struct{}

var errTinyProtocol = errors.New("tiny: bad piece")

func (d *tinyDecoder) Decode(event wire.SSEEvent) ([]models.ModelEvent, bool, error) {
	switch {
	case event.End:
		// The reply has no closing event of its own to tell it complete, so a
		// body that ends here was cut.
		return nil, false, nil
	case event.Name == "error":
		return nil, false, wire.Failure{Message: event.Data, Code: "tiny_error"}
	case event.Data == "BAD":
		return nil, false, errTinyProtocol
	case event.Data == "END":
		return []models.ModelEvent{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}, true, nil
	}
	return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: event.Data}}, false, nil
}

// tinyServer answers each call with the next handler; the last repeats. It
// records the headers and bodies it saw.
type tinyServer struct {
	*httptest.Server

	mu       sync.Mutex
	headers  []http.Header
	bodies   []string
	handlers []http.HandlerFunc
}

func newTinyServer(t *testing.T, handlers ...http.HandlerFunc) *tinyServer {
	t.Helper()
	s := &tinyServer{handlers: handlers}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.headers = append(s.headers, r.Header.Clone())
		s.bodies = append(s.bodies, string(body))
		handler := s.handlers[min(len(s.bodies)-1, len(s.handlers)-1)]
		s.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *tinyServer) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

// tinyReply writes the pieces of a whole reply.
func tinyReply(pieces ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, piece := range pieces {
			_, _ = w.Write([]byte("data: " + piece + "\n\n"))
		}
	}
}

// tinyCut writes pieces and drops the connection.
func tinyCut(t *testing.T, pieces ...string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, _ *http.Request) {
		var raw strings.Builder
		for _, piece := range pieces {
			raw.WriteString("data: " + piece + "\n\n")
		}
		dropConnection(t, w, raw.String())
	}
}

func tinyClient(t *testing.T, server *tinyServer, conn wire.Connection, opts ...wire.Option) *wire.Client {
	t.Helper()
	conn.Endpoint = server.URL + "/generate"
	client, err := wire.New(tinyWire{}, conn, models.ModelConfig{Name: "tiny-1", Facts: models.ModelFacts{Window: models.WindowTokens(8000)}},
		append([]wire.Option{wire.WithRetry(wire.Retry{Max: 2, Backoff: time.Millisecond, MaxWait: time.Second})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestACustomWireIsRestartedAfterACutWithOutputWhenASessionListens(t *testing.T) {
	server := newTinyServer(t, tinyCut(t, "half an ans"), tinyReply("the whole answer", "END"))
	client := tinyClient(t, server, wire.Connection{})
	session, err := core.NewSession(context.Background(), core.WithModel(client))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close(context.Background()) })
	recorder := testkit.RecordEvents(session)
	result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "the whole answer" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(recorder.OfKind(core.EventKindModelRetried)) != 1 || server.calls() != 2 {
		t.Fatalf("events = %v, calls = %d", recorder.Kinds(), server.calls())
	}
}
