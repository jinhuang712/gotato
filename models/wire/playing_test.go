package wire

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// playing serves the answers in turn, the last one again and again, and counts
// the requests.
func playing(t *testing.T, answers ...http.HandlerFunc) (string, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answers[min(int(calls.Add(1)), len(answers))-1](w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL, &calls
}

// refusing answers with status and body.
func refusing(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, body, status) }
}

// replying answers with lines as the events of a stream that ends cleanly.
func replying(t *testing.T, lines ...string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, _ *http.Request) { writeReply(t, w, lines) }
}

// cutting sends lines as the events of a stream and drops the connection.
func cutting(lines ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { dropConnection(w, lines...) }
}

// hangingUp closes the connection before it answers.
func hangingUp(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

// dropConnection sends lines as the events of a stream and closes the TCP
// connection with no end of the body, so the client reads
// io.ErrUnexpectedEOF: what a provider or proxy resetting mid-stream looks
// like. The handler does not go on after it.
func dropConnection(w http.ResponseWriter, lines ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, line := range lines {
		_, _ = io.WriteString(w, "data: "+line+"\n\n")
	}
	_ = http.NewResponseController(w).Flush()
	panic(http.ErrAbortHandler)
}

// receive waits for a value of from, or for its end, and fails the test when
// neither comes within a limit that only a hang reaches. It is testkit.Receive
// for this module, which cannot import testkit.
func receive[T any](t *testing.T, what string, from <-chan T) (value T) {
	t.Helper()
	const limit = 30 * time.Second
	select {
	case value = <-from:
	case <-time.After(limit):
		t.Fatalf("waited %s in vain for %s", limit, what)
	}
	return value
}

// open starts a call of client that ends with the test.
func open(t *testing.T, ctx context.Context, client *Client, request models.ModelRequest) models.ModelStream {
	t.Helper()
	stream, err := client.Stream(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

// streamOf is the stream of a request whose provider answers with lines.
func streamOf(t *testing.T, api API, request models.ModelRequest, lines []string, opts ...Option) models.ModelStream {
	t.Helper()
	url, _ := playing(t, replying(t, lines...))
	return open(t, context.Background(), newClientFor(t, api, url, modelOf(models.ModelFacts{}), opts...), request)
}

// toolsOf is a request that offers tools which take any object.
func toolsOf(ids ...string) models.ModelRequest {
	var request models.ModelRequest
	for _, id := range ids {
		request.Tools = append(request.Tools, models.ToolSpec{ID: id, InputSchema: []byte(`{"type":"object"}`)})
	}
	return request
}
