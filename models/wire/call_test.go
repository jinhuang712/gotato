package wire

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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

// refusing answers with status and a JSON error.
func refusing(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"no"}}`, status)
	}
}

// cutting begins a reply that yields no event, and drops the connection.
func cutting(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, _ *http.Request) { dropConnection(t, w, roleChunk) }
}

// answering is a whole chat reply that says "ok".
func answering(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, chatText("ok")+chatStop)
}

func openStream(t *testing.T, ctx context.Context, client *Client) models.ModelStream {
	t.Helper()
	stream, err := client.Stream(ctx, models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

// A call that failed for good stays failed: a later Recv neither sends the
// request again nor returns text.
func TestARefusalOfTheRequestSentAgainEndsTheCall(t *testing.T) {
	url, calls := playing(t, cutting(t), refusing(http.StatusUnauthorized), answering)
	stream := openStream(t, context.Background(), chatClientAt(t, url, WithRetry(quickRetry(2))))
	for range 2 {
		_, err := stream.Recv(context.Background())
		if failure, ok := errors.AsType[*Error](err); !ok || failure.StatusCode != http.StatusUnauthorized {
			t.Fatalf("err = %v, want the 401", err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("requests = %d, want 2", calls.Load())
	}
}

// Refusals and cuts share one budget: Retry.Max is how often the request is
// sent again, whatever went wrong.
func TestRefusalsAndCutsCountAgainstOneMax(t *testing.T) {
	url, calls := playing(t, refusing(http.StatusServiceUnavailable), cutting(t), refusing(http.StatusBadGateway), answering)
	stream := openStream(t, context.Background(), chatClientAt(t, url, WithRetry(quickRetry(2))))
	_, err := stream.Recv(context.Background())
	if failure, ok := errors.AsType[*Error](err); !ok || failure.StatusCode != http.StatusBadGateway {
		t.Fatalf("err = %v, want the 502", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("requests = %d, want 1 + Max", calls.Load())
	}
}

// A cut over HTTP/2 is a reset of the stream, which is no net.Error.
func TestACutOverHTTP2IsSentAgain(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			answering(w, r)
			return
		}
		_, _ = io.WriteString(w, roleChunk)
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	client, err := New(ChatCompletions{}, Connection{Endpoint: server.URL, HTTPClient: server.Client()}, modelOf(models.ModelFacts{}), WithRetry(quickRetry(1)))
	if err != nil {
		t.Fatal(err)
	}
	events, err := collectEvents(t, openStream(t, context.Background(), client))
	if err != nil || textOf(events) != "ok" || calls.Load() != 2 {
		t.Fatalf("text = %q, err = %v after %d requests", textOf(events), err, calls.Load())
	}
}

// The context of a Recv ends that Recv while the provider says nothing.
func TestTheContextOfARecvEndsIt(t *testing.T) {
	over := make(chan struct{})
	defer close(over)
	url, _ := playing(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, roleChunk)
		_ = http.NewResponseController(w).Flush()
		<-over
	})
	stream := openStream(t, context.Background(), chatClientAt(t, url))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	ended := make(chan error, 1)
	go func() { _, err := stream.Recv(ctx); ended <- err }()
	select {
	case err := <-ended:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want the deadline of the Recv", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Recv outlived its context")
	}
}

// Whoever gave Stream a reporter hears of every request sent again, by one
// count, wherever the fault was seen.
func TestTheReporterOfStreamHearsRefusalsAndCuts(t *testing.T) {
	url, _ := playing(t, refusing(http.StatusServiceUnavailable), cutting(t), answering)
	var heard []models.ModelRetry
	ctx := models.WithModelRetryReporter(context.Background(), func(retry models.ModelRetry) {
		retry.Wait = 0
		heard = append(heard, retry)
	})
	stream := openStream(t, ctx, chatClientAt(t, url, WithRetry(quickRetry(2))))
	if events, err := collectEvents(t, stream); err != nil || textOf(events) != "ok" {
		t.Fatalf("text = %q, err = %v", textOf(events), err)
	}
	want := []models.ModelRetry{{Attempt: 1, Error: "the provider answered 503"}, {Attempt: 2, Error: "the stream was cut off"}}
	if !slices.Equal(heard, want) {
		t.Fatalf("heard %+v, want %+v", heard, want)
	}
}

// A closed stream is over: the closed connection is not read as a cut.
func TestRecvAfterCloseSendsNothing(t *testing.T) {
	url, calls := playing(t, answering)
	stream := openStream(t, context.Background(), chatClientAt(t, url))
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Recv(context.Background()); !errors.Is(err, context.Canceled) || calls.Load() != 1 {
		t.Fatalf("err = %v after %d requests, want context.Canceled after 1", err, calls.Load())
	}
}
