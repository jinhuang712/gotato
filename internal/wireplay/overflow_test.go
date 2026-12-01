package wireplay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// refusingServer answers every request with status and body, and counts them.
func refusingServer(status int, body string, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// A rate limit that is still refused after the Client's own retries reaches
// the Run as a retryable model_failure.
func TestRateLimitReachesTheRunAsRetryable(t *testing.T) {
	var calls atomic.Int32
	server := refusingServer(http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, &calls)
	defer server.Close()
	client := newClientFor(t, wireOf(APIChatCompletions), server.URL, modelOf(models.ModelFacts{}), wire.WithRetry(wire.Retry{}))
	session, err := gotato.NewSession(context.Background(), gotato.WithModel(client))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	_, err = session.Prompt(context.Background(), models.UserMessage("hi"))
	if !models.IsCode(err, models.CodeModelFailure) || !models.Retryable(err) || models.NotRun(err) {
		t.Fatalf("err = %v, want a retryable model_failure that ran", err)
	}
}

func TestAnthropicContextWindowExceededIsAnOverflowNotAContinuation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, data := range []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"half"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"model_context_window_exceeded"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			writeSSE(t, w, data)
		}
	}))
	defer server.Close()
	client := newClientFor(t, wireOf(APIAnthropicMessages), server.URL, modelOf(models.ModelFacts{}), wire.WithRetry(wire.Retry{}))
	limits := gotato.DefaultLimits()
	limits.MaxTruncatedContinuations = 3
	session, err := gotato.NewSession(context.Background(), gotato.WithModel(client), gotato.WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if err == nil || result.Status != gotato.RunStatusFailed || result.Error == nil || result.Error.Code != models.CodeContextOverflow {
		t.Fatalf("result = %+v, err = %v; want a failed Run with context_overflow", result, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("model calls = %d, want 1: an overflow must not trigger an output-limit continuation", calls.Load())
	}
}

// The cache retention is a fact the team states. The Anthropic wire asks for
// the one-hour cache only at a retention of an hour or more, and Responses
// asks for prompt_cache_options only at exactly the 30 minutes it takes.
func TestCacheRetentionIsWhatTheWireAsksFor(t *testing.T) {
	cases := []struct {
		name      string
		api       API
		retention time.Duration
		want      string // a fragment of the encoded request, or "" for none
	}{
		{"anthropic, an hour", APIAnthropicMessages, time.Hour, `"ttl":"1h"`},
		{"anthropic, longer than an hour", APIAnthropicMessages, 2 * time.Hour, `"ttl":"1h"`},
		{"anthropic, shorter keeps the default", APIAnthropicMessages, 10 * time.Minute, ""},
		{"anthropic, none stated", APIAnthropicMessages, 0, ""},
		{"responses, 30 minutes", APIResponses, 30 * time.Minute, `"prompt_cache_options":{"ttl":"30m"}`},
		{"responses, another retention", APIResponses, 5 * time.Minute, ""},
		{"chat completions", APIChatCompletions, time.Hour, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := encodeWith(t, tc.api, models.ModelFacts{CacheRetention: tc.retention}, []models.Message{models.UserMessage("hi")})
			marker := `"ttl"`
			if tc.want != "" {
				marker = tc.want
			}
			if has := strings.Contains(body, marker); has != (tc.want != "") {
				t.Fatalf("contains %s = %v, want %v:\n%s", marker, has, tc.want != "", body)
			}
		})
	}
}
