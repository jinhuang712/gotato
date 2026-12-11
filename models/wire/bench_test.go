package wire_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// shippedWires are the wire APIs the package ships, each with the path the
// fake provider serves it on.
var shippedWires = []struct {
	name string
	api  wire.API
	path string
}{
	{wiretest.APIAnthropic, wire.AnthropicMessages{}, "/v1/messages"},
	{wiretest.APIResponses, wire.Responses{}, "/v1/responses"},
	{wiretest.APIChat, wire.ChatCompletions{}, "/v1/chat/completions"},
	{wiretest.APIGemini, wire.Gemini{}, "/v1beta/models/a-model:streamGenerateContent?alt=sse"},
}

// roundTrip is an http.RoundTripper from a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

// inProcess answers a request with handler, with no socket.
func inProcess(handler http.Handler) roundTrip {
	return func(request *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder.Result(), nil
	}
}

// replayed answers every request with a copy of the reply that first
// answered one, read whole, so a call after the first costs what the layer
// costs and nothing of a provider.
func replayed(first http.RoundTripper) roundTrip {
	var status int
	var header http.Header
	var body []byte
	return func(request *http.Request) (*http.Response, error) {
		if body == nil {
			response, err := first.RoundTrip(request)
			if err != nil {
				return nil, err
			}
			status, header = response.StatusCode, response.Header
			if body, err = io.ReadAll(response.Body); err != nil {
				return nil, err
			}
			_ = response.Body.Close()
		} else if request.Body != nil {
			_, _ = io.Copy(io.Discard, request.Body)
			_ = request.Body.Close()
		}
		return &http.Response{
			StatusCode: status,
			Header:     header.Clone(),
			Body:       io.NopCloser(bytes.NewReader(body)),
			Request:    request,
		}, nil
	}
}

// replayClient returns a Client of api whose requests are answered with the
// fake provider's reply to the first of them.
func replayClient(tb testing.TB, api wire.API, path string) *wire.Client {
	tb.Helper()
	client, err := wire.New(api, wire.Connection{
		Endpoint:   "http://provider.invalid" + path,
		APIKey:     "the-key",
		HTTPClient: &http.Client{Transport: replayed(inProcess(wiretest.New()))},
	}, models.ModelConfig{
		Name:  "a-model",
		Facts: models.ModelFacts{Window: models.WindowTokens(200_000)},
	})
	if err != nil {
		tb.Fatal(err)
	}
	return client
}

// A call of the layer apart from a Session: a request is encoded, its reply
// is decoded from a stream and built into one Message. The reply is replayed
// in memory, so the time and the allocations are the layer's own.
//
//	go test ./wire -run '^$' -bench Call -benchmem
func BenchmarkCall(b *testing.B) {
	for _, shipped := range shippedWires {
		b.Run(shipped.name, func(b *testing.B) {
			client := replayClient(b, shipped.api, shipped.path)
			b.ReportAllocs()
			for b.Loop() {
				message, err := ask(client, "hello")
				if err != nil || models.TextOf(message) != "fake: hello" {
					b.Fatalf("the reply = %q, %v", models.TextOf(message), err)
				}
			}
		})
	}
}

// The benchmark's call works on each shipped wire, the first time and from
// the replay, so the benchmark does not rot between the times it is run.
func TestTheBenchmarkedCallAnswers(t *testing.T) {
	for _, shipped := range shippedWires {
		client := replayClient(t, shipped.api, shipped.path)
		for range 2 {
			message, err := ask(client, "hello")
			if err != nil || models.TextOf(message) != "fake: hello" {
				t.Errorf("%s: the reply = %q, %v", shipped.name, models.TextOf(message), err)
			}
		}
	}
}
