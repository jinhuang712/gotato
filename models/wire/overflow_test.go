package wire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// refusingServer answers every request with status and body, and counts them.
func refusingServer(status int, body string, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func TestRefusedRequestIsContextOverflowOnEveryWireAPI(t *testing.T) {
	cases := []struct {
		name   string
		api    apiKind
		status int
		body   string
		want   bool
	}{
		{"chat 400", APIChatCompletions, 400, `{"error":{"message":"This model's maximum context length is 8192 tokens. However, your messages resulted in 9000 tokens.","code":"context_length_exceeded"}}`, true},
		{"chat 413", APIChatCompletions, 413, `{"error":{"message":"Prompt is too long"}}`, true},
		{"responses 400", APIResponses, 400, `{"error":{"message":"Your input exceeds the context window of this model."}}`, true},
		{"anthropic 400", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 210000 tokens > 200000 maximum"}}`, true},
		{"anthropic input plus max_tokens", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"input length and max_tokens exceed context limit: 190000 + 21333 > 200000"}}`, true},
		{"anthropic too many images", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"too many images and documents: 601 + 0 > 600"}}`, true},
		{"anthropic too much media", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"Too much media: 0 document pages + 603 images > 600"}}`, true},
		{"chat code only", APIChatCompletions, 400, `{"error":{"message":"Bad request","code":"context_length_exceeded"}}`, true},
		{"responses code only", APIResponses, 400, `{"error":{"message":"Invalid request","type":"invalid_request_error","code":"context_length_exceeded"}}`, true},
		{"type only", APIChatCompletions, 400, `{"error":{"message":"Bad request","type":"context_length_exceeded"}}`, true},
		{"numeric and null codes", APIChatCompletions, 400, `{"error":{"message":"Bad request","code":null,"type":"invalid_request_error"}}`, false},
		{"max_tokens alone is too large", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: 99999 > 8192, which is the maximum allowed number of output tokens for this model"}}`, false},
		{"output cap, chat", APIChatCompletions, 400, `{"error":{"message":"max_tokens is too large: 99999. This model supports at most 8192 completion tokens.","code":"invalid_value","type":"invalid_request_error"}}`, false},
		{"other 400", APIChatCompletions, 400, `{"error":{"message":"messages must not be empty"}}`, false},
		{"phrase on another status", APIChatCompletions, 500, `{"error":{"message":"maximum context length"}}`, false},
		{"gemini 400", APIGemini, 400, `{"error":{"code":400,"message":"The input token count (1050000) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}`, true},
		{"gemini array 400", APIGemini, 400, `[{"error":{"code":400,"message":"The input token count (1050000) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}]`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := refusingServer(tc.status, tc.body, &calls)
			defer server.Close()
			client := newClientFor(t, wireOf(tc.api), server.URL, modelOf(models.ModelFacts{}), WithRetry(Retry{}))
			_, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
			var modelErr *Error
			if !errors.As(err, &modelErr) {
				t.Fatalf("err = %v", err)
			}
			if modelErr.Overflow != tc.want || modelErr.ContextOverflow() != tc.want {
				t.Fatalf("Overflow = %v, want %v (%+v)", modelErr.Overflow, tc.want, modelErr)
			}
			if tc.want && modelErr.Retryable() {
				t.Fatalf("an overflow must not be retried: %+v", modelErr)
			}
			if calls.Load() != 1 {
				t.Fatalf("HTTP attempts = %d, want 1", calls.Load())
			}
		})
	}
}

// phraseClassifier is DefaultClassifier plus a team's own wording for an
// overflow, in a message or in a code, as a team wraps it with WithClassifier.
func phraseClassifier(phrases ...string) Classifier {
	return func(f Failure) Verdict {
		v := DefaultClassifier(f)
		for _, phrase := range phrases {
			phrase = strings.ToLower(strings.TrimSpace(phrase))
			if phrase == "" {
				continue
			}
			if strings.Contains(strings.ToLower(f.Message), phrase) || strings.EqualFold(strings.TrimSpace(f.Code), phrase) || strings.EqualFold(strings.TrimSpace(f.Type), phrase) {
				v.Overflow, v.Retryable = true, false
			}
		}
		return v
	}
}

func TestAWrappedClassifierAddsTheTeamsOwnOverflowWording(t *testing.T) {
	body := `{"error":{"message":"The request is bigger than we take","code":"Request_Too_Big","type":"invalid_request_error"}}`
	for name, phrases := range map[string][]string{"none": nil, "message": {"bigger than we take"}, "code": {" REQUEST_too_big "}} {
		var calls atomic.Int32
		server := refusingServer(400, body, &calls)
		client := newClientFor(t, ChatCompletions{}, server.URL, modelOf(models.ModelFacts{}), WithRetry(Retry{}), WithClassifier(phraseClassifier(phrases...)))
		_, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
		server.Close()
		var modelErr *Error
		if !errors.As(err, &modelErr) {
			t.Fatalf("%s: err = %v", name, err)
		}
		if want := name != "none"; modelErr.Overflow != want {
			t.Errorf("%s: Overflow = %v, want %v", name, modelErr.Overflow, want)
		}
	}
	// The defaults still apply next to a team's own phrases.
	var calls atomic.Int32
	server := refusingServer(400, `{"error":{"message":"prompt is too long"}}`, &calls)
	defer server.Close()
	client := newClientFor(t, ChatCompletions{}, server.URL, modelOf(models.ModelFacts{}), WithRetry(Retry{}), WithClassifier(phraseClassifier("x")))
	_, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	var modelErr *Error
	if !errors.As(err, &modelErr) || !modelErr.Overflow {
		t.Fatalf("err = %v", err)
	}
}

func TestAWrappedClassifierReachesStreamErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"error\",\"code\":\"too_much_context\",\"message\":\"nope\"}\n\n"))
	}))
	defer server.Close()
	client := newClientFor(t, Responses{}, server.URL, modelOf(models.ModelFacts{}), WithRetry(Retry{}), WithClassifier(phraseClassifier("too_much_context")))
	stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	_, err = collectEvents(t, stream)
	var modelErr *Error
	if !errors.As(err, &modelErr) || !modelErr.ContextOverflow() {
		t.Fatalf("err = %v", err)
	}
}

func TestOverflowErrorFlowsThroughAWrappedError(t *testing.T) {
	var err error = &Error{StatusCode: 400, Message: "prompt is too long", Overflow: true}
	var overflow interface{ ContextOverflow() bool }
	if !errors.As(err, &overflow) || !overflow.ContextOverflow() {
		t.Fatal("the Error is not found by its method")
	}
	var nilErr *Error
	if nilErr.ContextOverflow() {
		t.Fatal("a nil Error is an overflow")
	}
}

func TestResponsesStreamErrorNamesOverflow(t *testing.T) {
	for _, event := range []string{
		`{"type":"error","code":"context_length_exceeded","message":"Input is too large"}`,
		`{"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"too much"}}}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: " + event + "\n\n"))
		}))
		client := newClientFor(t, wireOf(APIResponses), server.URL, modelOf(models.ModelFacts{}), WithRetry(Retry{}))
		stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = collectEvents(t, stream)
		_ = stream.Close()
		server.Close()
		var modelErr *Error
		if !errors.As(err, &modelErr) || !modelErr.ContextOverflow() {
			t.Fatalf("%s: err = %v", event, err)
		}
	}
}

func TestAnthropicStreamErrorNamesOverflow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(t, w, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long"}}`)
	}))
	defer server.Close()
	client := newClientFor(t, wireOf(APIAnthropicMessages), server.URL, modelOf(models.ModelFacts{}), WithRetry(Retry{}))
	stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	_, err = collectEvents(t, stream)
	var modelErr *Error
	if !errors.As(err, &modelErr) || !modelErr.ContextOverflow() {
		t.Fatalf("err = %v", err)
	}
}

// The window must be stated: a number, or "unknown" written out.
func TestNewRequiresAStatedContextWindow(t *testing.T) {
	conn := Connection{Endpoint: "https://gw.example.com/v1/chat/completions"}
	if _, err := New(ChatCompletions{}, conn, models.ModelConfig{Name: "m"}); err == nil {
		t.Fatal("a window left out was accepted")
	}
	client, err := New(ChatCompletions{}, conn, models.ModelConfig{Name: "m", Facts: models.ModelFacts{Window: models.WindowUnknown()}})
	if err != nil || client.Config().Facts.Window.Tokens() != 0 || !client.Config().Facts.Window.Stated() {
		t.Fatalf("unknown window: %v, err %v", client, err)
	}
	client, err = New(ChatCompletions{}, conn, models.ModelConfig{Name: "m", Facts: models.ModelFacts{Window: models.WindowTokens(200000)}})
	if err != nil || client.Config().Facts.Window.Tokens() != 200000 {
		t.Fatalf("window = %v, err %v", client, err)
	}
	if _, err := New(ChatCompletions{}, conn, models.ModelConfig{Name: "m", Facts: models.ModelFacts{Window: models.WindowTokens(-1)}}); err == nil {
		t.Fatal("a negative window was accepted")
	}
}

// A refusal as too long that names the request's limit in tokens says it by
// ContextLimit, in each provider's wording; one that does not says 0.
func TestARefusalNamesItsLimitWhenItsWordingDoes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message string
		want    int
	}{
		{"chat", "This model's maximum context length is 8192 tokens. However, your messages resulted in 9000 tokens.", 8192},
		{"chat with separators", "This model's maximum context length is 128,000 tokens.", 128000},
		{"anthropic", "prompt is too long: 210000 tokens > 200000 maximum", 200000},
		{"anthropic with max_tokens", "input length and max_tokens exceed context limit: 190000 + 21333 > 200000", 200000},
		{"responses", "Your input exceeds the context window of 400000 tokens.", 400000},
		{"a count of images is no limit in tokens", "too many images and documents: 601 + 0 > 600", 0},
		{"a count of media is no limit in tokens", "Too much media: 0 document pages + 603 images > 600", 0},
		{"no number", "Prompt is too long", 0},
		{"a number that is not a limit", "prompt is too long for 3 items", 0},
	} {
		verdict := DefaultClassifier(Failure{Status: 400, Message: tc.message, Type: "context_length_exceeded"})
		err := newError(Failure{Status: 400, Message: tc.message}, verdict)
		if got := err.ContextLimit(); got != tc.want {
			t.Errorf("%s: ContextLimit = %d, want %d", tc.name, got, tc.want)
		}
	}
	if got := newError(Failure{Status: 500, Message: "maximum context length is 8192 tokens"}, DefaultClassifier(Failure{Status: 500, Message: "maximum context length is 8192 tokens"})).ContextLimit(); got != 0 {
		t.Errorf("an error that is no overflow names the limit %d", got)
	}
	var none *Error
	if none.ContextLimit() != 0 {
		t.Error("a nil error names a limit")
	}
}
