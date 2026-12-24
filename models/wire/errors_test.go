package wire

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
)

// An Error keeps the start of a long text, wherever the provider told it and
// with no character split, while the Classifier reads the whole.
func TestALongTextIsCutWhereverItWasTold(t *testing.T) {
	long := "a" + strings.Repeat("é", 2000)
	overflow := long + " maximum context length is 8192 tokens"
	for name, answer := range map[string]http.HandlerFunc{
		"plain body":  refusing(http.StatusBadRequest, overflow),
		"JSON body":   refusing(http.StatusBadRequest, `{"error":{"message":"`+overflow+`"}}`),
		"in a stream": replying(t, `{"error":{"message":"`+overflow+`"}}`),
	} {
		url, _ := playing(t, answer)
		stream, err := chatClientAt(t, url).Stream(context.Background(), hello())
		if err == nil {
			_, err = collectEvents(t, stream)
		}
		failure := asModelError(t, err)
		if len(failure.Message) > maxErrorMessageBytes || !utf8.ValidString(failure.Message) || !strings.Contains(failure.Message, "aéé") {
			t.Errorf("%s: the Message has %d bytes, valid %v", name, len(failure.Message), utf8.ValidString(failure.Message))
		}
		if !failure.Overflow || failure.ContextLimit() != 8192 {
			t.Errorf("%s: overflow %v with limit %d, want what the end of the text says", name, failure.Overflow, failure.ContextLimit())
		}
	}
}

func TestReadErrorBodyParsesGoogleArrayAndStatus(t *testing.T) {
	raw := `[{"error":{"code":402,"message":"Your prepayment credits are depleted.","status":"RESOURCE_EXHAUSTED"}}]`
	body := readErrorBody(strings.NewReader(raw))
	if body.Message != "Your prepayment credits are depleted." || body.Code != "402" || body.Type != "RESOURCE_EXHAUSTED" {
		t.Fatalf("body = %+v", body)
	}
}

// publicError is the shape of the runtime's PublicError: an error with a text
// safe to show. internal/wireplay holds that *Error is one.
type publicError interface {
	error
	Public() string
}

func TestErrorIsPublicAndKeepsTheTransportCauseHidden(t *testing.T) {
	cause := errors.New(`Post "https://gateway.internal/v1/messages": dial tcp 10.0.0.5: refused`)
	sent := &Error{Message: "the request could not be sent", cause: cause}
	var public publicError
	if !errors.As(error(sent), &public) {
		t.Fatal("wire.Error is not a public error")
	}
	if strings.Contains(public.Public(), "gateway.internal") || !errors.Is(sent, cause) {
		t.Fatalf("public text %q, cause kept = %v", public.Public(), errors.Is(sent, cause))
	}
	refused := &Error{StatusCode: 400, Message: "model not found"}
	if got := refused.Public(); got != "model: HTTP 400: model not found" {
		t.Fatalf("public text = %q", got)
	}
}

// streamErrorCases are errors a provider tells in the middle of a stream, with
// whether they are transient. Every wire classifies by the same rule.
var streamErrorCases = []struct {
	name      string
	api       apiKind
	frames    []string
	retryable bool
}{
	{"anthropic overloaded", APIAnthropicMessages, []string{`{"type":"message_start","message":{"usage":{}}}`, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`}, true},
	{"anthropic api_error", APIAnthropicMessages, []string{`{"type":"error","error":{"type":"api_error","message":"boom"}}`}, true},
	{"anthropic invalid request", APIAnthropicMessages, []string{`{"type":"error","error":{"type":"invalid_request_error","message":"bad"}}`}, false},
	{"chat server_error type", APIChatCompletions, []string{`{"error":{"type":"server_error","message":"boom"}}`}, true},
	{"chat rate limit code", APIChatCompletions, []string{`{"error":{"code":"rate_limit_exceeded","message":"slow down"}}`}, true},
	{"chat invalid request", APIChatCompletions, []string{`{"error":{"type":"invalid_request_error","message":"bad"}}`}, false},
	{"chat quota", APIChatCompletions, []string{`{"error":{"code":"insufficient_quota","type":"insufficient_quota","message":"no balance"}}`}, false},
	{"responses failed server_error", APIResponses, []string{`{"type":"response.failed","response":{"error":{"code":"server_error","message":"boom"}}}`}, true},
	{"responses error rate limit", APIResponses, []string{`{"type":"error","code":"rate_limit_exceeded","message":"slow down"}`}, true},
	{"responses failed invalid prompt", APIResponses, []string{`{"type":"response.failed","response":{"error":{"code":"invalid_prompt","message":"bad"}}}`}, false},
	{"responses failed plan limit", APIResponses, []string{`{"type":"response.failed",` +
		`"response":{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"rate limit reached"}}}`}, false},
	{"gemini unavailable", APIGemini, []string{`{"error":{"code":503,"status":"UNAVAILABLE","message":"Service unavailable"}}`}, true},
	{"gemini invalid argument", APIGemini, []string{`{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"bad argument"}}`}, false},
}

// A ChatGPT plan's usage limit refused before the stream opens is sent once,
// and its text says the plan's limit was reached.
func TestAPlanLimitIsNotRetriedAndSaysSo(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"slow down"}}`)
	}))
	defer server.Close()
	client, err := New(Responses{}, Connection{Endpoint: server.URL}, modelOf(models.ModelFacts{}), WithRetry(Retry{Max: 3, Backoff: time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	var modelErr *Error
	if !errors.As(err, &modelErr) || modelErr.Retryable() || !strings.Contains(modelErr.Message, "usage limit was reached") {
		t.Fatalf("err = %v, want a refusal that is not retryable and names the plan's limit", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestStreamErrorsAreClassifiedAlikeOnEveryWire(t *testing.T) {
	for _, tc := range streamErrorCases {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				for _, frame := range tc.frames {
					writeSSE(t, w, frame)
				}
			}))
			defer server.Close()
			client := newClientFor(t, wireOf(tc.api), server.URL, modelOf(models.ModelFacts{}))
			stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stream.Close() }()
			_, err = collectEvents(t, stream)
			var modelErr *Error
			if !errors.As(err, &modelErr) {
				t.Fatalf("err = %v, want *Error", err)
			}
			if modelErr.Retryable() != tc.retryable {
				t.Fatalf("Retryable() = %v, want %v (%v)", modelErr.Retryable(), tc.retryable, err)
			}
			want := int32(1)
			if tc.retryable {
				want += int32(quickRetry(2).Max)
			}
			if got := requests.Load(); got != want {
				t.Fatalf("requests = %d, want %d: what may pass is sent again, up to the Max of the Retry", got, want)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestTransportErrorsRetryOnlyWhatCanPass(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		retryable bool
	}{
		{"unknown authority", x509.UnknownAuthorityError{}, false},
		{"bad certificate", x509.CertificateInvalidError{Reason: x509.Expired}, false},
		{"hostname mismatch", x509.HostnameError{Host: "h"}, false},
		{"no such host", &net.DNSError{Err: "no such host", Name: "typo.example", IsNotFound: true}, false},
		{"connection reset", syscall.ECONNRESET, true},
		{"timeout", timeoutError{}, true},
		{"refused", syscall.ECONNREFUSED, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				attempts.Add(1)
				return nil, tc.err
			})}
			client, err := New(ChatCompletions{}, Connection{Endpoint: "http://example.invalid/v1/chat/completions", HTTPClient: httpClient}, modelOf(models.ModelFacts{}),
				WithRetry(Retry{Max: 2, Backoff: time.Millisecond}))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
			var modelErr *Error
			if !errors.As(err, &modelErr) {
				t.Fatalf("err = %v, want *Error", err)
			}
			if modelErr.Retryable() != tc.retryable {
				t.Fatalf("Retryable() = %v, want %v", modelErr.Retryable(), tc.retryable)
			}
			want := int32(1)
			if tc.retryable {
				want = 3
			}
			if got := attempts.Load(); got != want {
				t.Fatalf("attempts = %d, want %d", got, want)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("the cause is not reachable with errors.Is: %v", err)
			}
		})
	}
}
