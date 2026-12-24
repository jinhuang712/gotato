package wire

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func TestClientHonorsRetryAfter(t *testing.T) {
	url, calls := playing(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("retry-after-ms", "50")
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}, answering)
	start := time.Now()
	events, err := collectEvents(t, open(t, context.Background(), chatClientAt(t, url, WithRetry(quickRetry(1))), hello()))
	if err != nil || textOf(events) != "ok" || calls.Load() != 2 {
		t.Fatalf("text = %q, err = %v after %d requests", textOf(events), err, calls.Load())
	}
	if elapsed := time.Since(start); elapsed < 50*time.Millisecond {
		t.Fatalf("retry did not honor retry-after-ms: %s", elapsed)
	}
}

func TestClientDoesNotRetryTerminalQuota(t *testing.T) {
	url, calls := playing(t, refusing(http.StatusTooManyRequests, `{"error":{"message":"You exceeded your current quota: insufficient_quota"}}`))
	_, err := chatClientAt(t, url, WithRetry(quickRetry(3))).Stream(context.Background(), hello())
	if failure := asModelError(t, err); failure.Retryable() || calls.Load() != 1 {
		t.Fatalf("err = %+v after %d requests, want a final refusal after 1", failure, calls.Load())
	}
}

// A transport error names the endpoint's URL and host; Error.Message is read
// by clients, so it is fixed text, and the transport error stays the cause.
func TestTransportErrorMessageDoesNotNameTheEndpoint(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tlsServer.Close()
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	for name, endpoint := range map[string]string{"not retried (unknown authority)": tlsServer.URL, "retried and out of attempts": closedURL} {
		t.Run(name, func(t *testing.T) {
			_, err := chatClientAt(t, endpoint, WithRetry(quickRetry(2))).Stream(context.Background(), hello())
			gerr := asModelError(t, err)
			host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
			if strings.Contains(gerr.Message, host) || strings.Contains(gerr.Message, "127.0.0.1") {
				t.Errorf("Message %q names the endpoint", gerr.Message)
			}
			if gerr.Unwrap() == nil {
				t.Error("the transport error is not the cause")
			}
		})
	}
}

// A redirect is not followed: net/http would send the prompt, and each key it
// does not know, to the host the redirect names. A client that says how it
// follows redirects keeps its own rule.
func TestTheKeyAndThePromptFollowNoRedirect(t *testing.T) {
	for _, api := range wireAPIs {
		elsewhere, reached := playing(t, replying(t, textReply[api]...))
		url, calls := playing(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere, http.StatusTemporaryRedirect)
		})
		_, err := newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})).Stream(context.Background(), hello())
		failure := asModelError(t, err)
		if reached.Load() != 0 || calls.Load() != 1 || failure.StatusCode != http.StatusTemporaryRedirect || failure.Retryable() {
			t.Fatalf("%s: %d requests went on, err = %v after %d, want a refusal", api, reached.Load(), err, calls.Load())
		}
		if strings.Contains(failure.Public(), "127.0.0.1") || !strings.Contains(failure.Unwrap().Error(), elsewhere) {
			t.Errorf("%s: public text %q, cause %v, want the address in the cause alone", api, failure.Public(), failure.Unwrap())
		}

		follows, err := New(wireOf(api), Connection{Endpoint: url, HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}}, modelOf(models.ModelFacts{}))
		if err != nil {
			t.Fatal(err)
		}
		if events, err := collectEvents(t, open(t, context.Background(), follows, hello())); err != nil || textOf(events) != "ok" {
			t.Errorf("%s: a client with a rule of its own: text = %q, err = %v", api, textOf(events), err)
		}
	}
}

// A provider that answers 200 with a JSON error body, not a stream, has its
// message surfaced. The retry class is the table of mid-stream errors: an
// authentication error is not sent again, an overload is.
func TestA200WithAJSONErrorBodySurfacesTheProvidersError(t *testing.T) {
	for _, api := range []apiKind{APIChatCompletions, APIResponses, APIAnthropicMessages} {
		for _, tc := range []struct {
			name, body, message string
			retryable           bool
			requests            int32
		}{
			{"auth", `{"error":{"message":"invalid api key","type":"authentication_error"}}`, "invalid api key", false, 1},
			{"overloaded", `{"type":"error","error":{"message":"busy now","type":"overloaded_error"}}`, "busy now", true, 3},
		} {
			t.Run(string(api)+"/"+tc.name, func(t *testing.T) {
				url, calls := playing(t, func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, "\n "+tc.body)
				})
				stream, err := newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})).Stream(context.Background(), hello())
				if err == nil {
					_, err = collectEvents(t, stream)
				}
				if failure := asModelError(t, err); !strings.Contains(failure.Message, tc.message) || failure.Retryable() != tc.retryable || calls.Load() != tc.requests {
					t.Fatalf("err = %+v after %d requests, want %q, retryable %v, after %d", failure, calls.Load(), tc.message, tc.retryable, tc.requests)
				}
			})
		}
	}
}
