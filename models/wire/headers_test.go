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

// A host attaches per-conversation headers through the Run context. The
// innermost WithRequestHeaders wins, and each request carries only its own
// context's values.
func TestRequestHeadersFromContext(t *testing.T) {
	server := newHeaderServer(t, APIChatCompletions)
	setup := clientSetup{wire: ChatCompletions{}, conn: Connection{Headers: map[string]string{"X-Team": "a"}}, model: modelOf(models.ModelFacts{})}
	for _, session := range []string{"conversation-1", "conversation-2"} {
		ctx := WithRequestHeaders(context.Background(), map[string]string{"X-Session": session, "X-Team": "b", "X-Run": "r"})
		ctx = WithRequestHeaders(ctx, map[string]string{"X-Team": "c"})
		header := server.send(t, setup, ctx, hello())
		if header.Get("X-Session") != session || header.Get("X-Team") != "c" || header.Get("X-Run") != "r" {
			t.Fatalf("headers of %s = %v", session, header)
		}
	}
	if header := server.send(t, setup, context.Background(), hello()); header.Get("X-Session") != "" || header.Get("X-Team") != "a" {
		t.Fatalf("headers of a request with none in its context = %v", header)
	}
	if requestHeaders(context.Background()) != nil {
		t.Fatal("an empty context carries headers")
	}
}

// The input tokens a chat provider read from its cache and wrote to it, by
// each name providers give them. The read is the largest of the names given,
// both are capped so that read + write never exceeds InputTokens, and nothing
// changes the input count.
func TestChatCacheUsage(t *testing.T) {
	for _, tc := range []struct {
		name, usage string
		read, write uint64
	}{
		{"OpenAI's name", `"prompt_tokens_details":{"cached_tokens":64}`, 64, 0},
		{"DeepSeek's name", `"prompt_cache_hit_tokens":80`, 80, 0},
		{"DeepSeek's name above input is capped", `"prompt_cache_hit_tokens":800`, 100, 0},
		{"Anthropic's read alone", `"cache_read_input_tokens":70`, 70, 0},
		{"Anthropic's write alone", `"cache_creation_input_tokens":30`, 0, 30},
		{"Anthropic's both", `"cache_read_input_tokens":60,"cache_creation_input_tokens":40`, 60, 40},
		{"none", `"prompt_tokens_details":{}`, 0, 0},
		{"read is the largest name", `"prompt_tokens_details":{"cached_tokens":64},"cache_read_input_tokens":50`, 64, 0},
		{"read above input is capped", `"cache_read_input_tokens":500`, 100, 0},
		{"write is capped by what read leaves", `"cache_read_input_tokens":80,"cache_creation_input_tokens":90`, 80, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := replyOf(t, newDecoderFor(APIChatCompletions), []string{
				`{"choices":[{"delta":{"content":"x"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105,` + tc.usage + `}}`, `[DONE]`,
			})
			if got := reply.Usage; got.CacheReadTokens != tc.read || got.CacheWriteTokens != tc.write || got.InputTokens != 100 || got.TotalTokens != 105 {
				t.Fatalf("usage %+v, want read %d write %d input 100", got, tc.read, tc.write)
			}
		})
	}
}

// A setting that can never work is refused by New, not found on the first
// request and sent again as if the network had failed.
func TestNewRefusesAHeaderOrEndpointThatCanNeverBeSent(t *testing.T) {
	for name, conn := range map[string]Connection{
		"cache key header": {Endpoint: "http://h/x", CacheKeyHeader: "session(id"},
		"header name":      {Endpoint: "http://h/x", Headers: map[string]string{"bad name": "v"}},
		"header value":     {Endpoint: "http://h/x", Headers: map[string]string{"X-A": "a\r\nX-B: b"}},
		"endpoint scheme":  {Endpoint: "ftp://h/x"},
		"endpoint no host": {Endpoint: "http:///x"},
		"endpoint garbage": {Endpoint: "http://h\x7f/x"},
		"no endpoint":      {},
	} {
		if _, err := New(ChatCompletions{}, conn, modelOf(models.ModelFacts{})); err == nil {
			t.Errorf("New accepted %s", name)
		}
	}
}

// A per-request header that net/http refuses fails the call once, not
// retryable.
func TestAnInvalidRequestHeaderIsNotRetried(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer server.Close()
	client, err := New(ChatCompletions{}, Connection{Endpoint: server.URL}, modelOf(models.ModelFacts{}), WithRetry(Retry{Max: 3, Backoff: time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithRequestHeaders(context.Background(), map[string]string{"bad name": "v"})
	_, err = client.Stream(ctx, models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	var failure *Error
	if !errors.As(err, &failure) || failure.Retryable() || hits.Load() != 0 {
		t.Fatalf("err = %v, retryable and %d requests; want a plain Error and no request", err, hits.Load())
	}
}
