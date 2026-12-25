package wire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// countingServer answers 429 with "Retry-After: 0" (so a retry waits for
// nothing) for the first fail calls, then a whole chat reply. It counts calls.
func countingServer(t *testing.T, fail, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if int(calls.Add(1)) <= fail {
			w.Header().Set("Retry-After", "0")
			http.Error(w, `{"error":{"message":"try later"}}`, status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(chatText("ok") + chatStop))
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

func chatClientAt(t *testing.T, endpoint string, opts ...Option) *Client {
	t.Helper()
	client, err := New(ChatCompletions{}, Connection{Endpoint: endpoint}, modelOf(models.ModelFacts{}), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestRetryZeroValueTurnsRetriesOff(t *testing.T) {
	server, calls := countingServer(t, 1, http.StatusServiceUnavailable)
	client := chatClientAt(t, server.URL, WithRetry(Retry{}))
	_, err := client.Stream(context.Background(), models.ModelRequest{})
	var gerr *Error
	if !errors.As(err, &gerr) || gerr.StatusCode != http.StatusServiceUnavailable || !gerr.Retryable() || calls.Load() != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls.Load())
	}
}

// With no WithRetry the Client sends again twice: three attempts in all. The
// provider's Retry-After (0 here) wins over the backoff, so this is fast.
func TestTheDefaultRetryIsTwoRetries(t *testing.T) {
	server, calls := countingServer(t, 2, http.StatusTooManyRequests)
	client := chatClientAt(t, server.URL)
	stream, err := client.Stream(context.Background(), models.ModelRequest{})
	if err != nil || calls.Load() != 3 {
		t.Fatalf("err = %v, calls = %d, want 3", err, calls.Load())
	}
	_ = stream.Close()

	server, calls = countingServer(t, 3, http.StatusTooManyRequests)
	client = chatClientAt(t, server.URL)
	_, err = client.Stream(context.Background(), models.ModelRequest{})
	var gerr *Error
	if !errors.As(err, &gerr) || gerr.StatusCode != http.StatusTooManyRequests || calls.Load() != 3 {
		t.Fatalf("err = %v, calls = %d, want a 429 after 3 attempts", err, calls.Load())
	}
}

func TestRetryMaxIsHonoured(t *testing.T) {
	for _, retries := range []int{1, 3, 5} {
		server, calls := countingServer(t, 100, http.StatusServiceUnavailable)
		client := chatClientAt(t, server.URL, WithRetry(quickRetry(retries)))
		_, err := client.Stream(context.Background(), models.ModelRequest{})
		if err == nil || int(calls.Load()) != retries+1 {
			t.Errorf("Max %d: err = %v, calls = %d, want %d", retries, err, calls.Load(), retries+1)
		}
	}
}

// A retry that fixes only some of its fields takes the default of the rest.
func TestRetryFieldsLeftZeroTakeTheDefaultsWhenRetrying(t *testing.T) {
	for _, tc := range []struct{ in, want Retry }{
		{Retry{Max: 1}, Retry{Max: 1, Backoff: DefaultRetry.Backoff, MaxWait: DefaultRetry.MaxWait}},
		{Retry{Max: 4, Backoff: time.Second}, Retry{Max: 4, Backoff: time.Second, MaxWait: DefaultRetry.MaxWait}},
		{Retry{Max: 4, MaxWait: time.Second}, Retry{Max: 4, Backoff: DefaultRetry.Backoff, MaxWait: time.Second}},
		{Retry{Backoff: time.Second, MaxWait: time.Minute}, Retry{}},
		{Retry{}, Retry{}},
	} {
		client := chatClientAt(t, "http://127.0.0.1:1/chat", WithRetry(tc.in))
		if client.retry != tc.want {
			t.Errorf("WithRetry(%+v) = %+v, want %+v", tc.in, client.retry, tc.want)
		}
	}
}

// The provider's Retry-After never holds a Run longer than MaxWait.
func TestRetryAfterIsCappedByMaxWait(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "3600")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(chatText("ok") + chatStop))
	}))
	defer server.Close()
	client := chatClientAt(t, server.URL, WithRetry(Retry{Max: 1, Backoff: time.Millisecond, MaxWait: 30 * time.Millisecond}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	stream, err := client.Stream(ctx, models.ModelRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Retry-After: 3600 was waited out: %v", elapsed)
	}
	if calls.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", calls.Load())
	}
}

// The wait is the backoff, which grows with the attempt, or a Retry-After, each
// no more than MaxWait. Whatever it is, callers that were refused together do
// not come back together: each waits up to a quarter longer.
func TestAWaitIsCappedAndSpreadOut(t *testing.T) {
	const callers = 100
	retry := Retry{Max: 5, Backoff: 10 * time.Second, MaxWait: time.Minute}
	asks := func(name, value string) http.Header { return http.Header{name: {value}} }
	for name, c := range map[string]struct {
		attempt int
		header  http.Header
		least   time.Duration
	}{
		"the backoff":                    {1, nil, 10 * time.Second},
		"the backoff of the next":        {2, nil, 20 * time.Second},
		"a backoff at the cap":           {10, nil, time.Minute},
		"what the provider asks":         {4, asks("Retry-After", "43"), 43 * time.Second},
		"what it asks in milliseconds":   {4, asks("Retry-After-Ms", "200"), 200 * time.Millisecond},
		"what it asks when over the cap": {1, asks("Retry-After", "3600"), time.Minute},
	} {
		waits := map[time.Duration]bool{}
		for range callers {
			got := retry.wait(c.attempt, c.header)
			if got < c.least || got > c.least+c.least/4 {
				t.Errorf("%s: a wait of %v, want %v to %v", name, got, c.least, c.least+c.least/4)
			}
			waits[got] = true
		}
		if len(waits) < callers/2 {
			t.Errorf("%s: %d callers came back at %d moments", name, callers, len(waits))
		}
	}
}

// The restarts of a cut stream count against the same Max, and Retry{} turns
// them off.
func TestRetryMaxBoundsTheRestartsOfACutStream(t *testing.T) {
	for _, retries := range []int{0, 1, 2} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			dropConnection(w)
		}))
		client := chatClientAt(t, server.URL, WithRetry(quickRetry(retries)))
		stream, err := client.Stream(context.Background(), models.ModelRequest{})
		if err == nil {
			_, err = collectEvents(t, stream)
			_ = stream.Close()
		}
		var gerr *Error
		if !errors.As(err, &gerr) || !gerr.Retryable() || gerr.Message != streamInterruptedMessage || int(calls.Load()) != retries+1 {
			t.Errorf("Max %d: err = %v, calls = %d, want %d", retries, err, calls.Load(), retries+1)
		}
		server.Close()
	}
}
