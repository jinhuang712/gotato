package wire

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestRefusedRequestIsContextOverflowOnEveryWireAPI(t *testing.T) {
	cases := []struct {
		name   string
		api    apiKind
		status int
		body   string
		want   bool
	}{
		{"chat 400", APIChatCompletions, 400,
			`{"error":{"message":"This model's maximum context length is 8192 tokens. However, your messages resulted in 9000 tokens.","code":"context_length_exceeded"}}`, true},
		{"chat 413", APIChatCompletions, 413, `{"error":{"message":"Prompt is too long"}}`, true},
		{"responses 400", APIResponses, 400, `{"error":{"message":"Your input exceeds the context window of this model."}}`, true},
		{"anthropic 400", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 210000 tokens > 200000 maximum"}}`, true},
		{"anthropic input plus max_tokens", APIAnthropicMessages, 400,
			`{"type":"error","error":{"type":"invalid_request_error","message":"input length and max_tokens exceed context limit: 190000 + 21333 > 200000"}}`, true},
		{"anthropic too many images", APIAnthropicMessages, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"too many images and documents: 601 + 0 > 600"}}`, true},
		{"anthropic too much media", APIAnthropicMessages, 400,
			`{"type":"error","error":{"type":"invalid_request_error","message":"Too much media: 0 document pages + 603 images > 600"}}`, true},
		{"anthropic too large for many images", APIAnthropicMessages, 400,
			`{"type":"error","error":{"type":"invalid_request_error","message":"messages.4: image dimensions exceed max allowed size for many-image requests: 2000 pixels"}}`, true},
		{"anthropic 413", APIAnthropicMessages, 413, `{"type":"error","error":{"type":"request_too_large","message":"Request exceeds the maximum size"}}`, true},
		{"413 of a proxy", APIChatCompletions, 413, `<html><h1>413 Request Entity Too Large</h1></html>`, true},
		{"chat code only", APIChatCompletions, 400, `{"error":{"message":"Bad request","code":"context_length_exceeded"}}`, true},
		{"responses code only", APIResponses, 400, `{"error":{"message":"Invalid request","type":"invalid_request_error","code":"context_length_exceeded"}}`, true},
		{"type only", APIChatCompletions, 400, `{"error":{"message":"Bad request","type":"context_length_exceeded"}}`, true},
		{"numeric and null codes", APIChatCompletions, 400, `{"error":{"message":"Bad request","code":null,"type":"invalid_request_error"}}`, false},
		{"max_tokens alone is too large", APIAnthropicMessages, 400,
			`{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: 99999 > 8192, which is the maximum allowed number of output tokens for this model"}}`, false},
		{"output cap, chat", APIChatCompletions, 400,
			`{"error":{"message":"max_tokens is too large: 99999. This model supports at most 8192 completion tokens.","code":"invalid_value","type":"invalid_request_error"}}`, false},
		{"other 400", APIChatCompletions, 400, `{"error":{"message":"messages must not be empty"}}`, false},
		{"phrase on another status", APIChatCompletions, 500, `{"error":{"message":"maximum context length"}}`, false},
		{"gemini 400", APIGemini, 400,
			`{"error":{"code":400,"message":"The input token count (1050000) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}`, true},
		{"gemini array 400", APIGemini, 400,
			`[{"error":{"code":400,"message":"The input token count (1050000) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}]`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, calls := playing(t, refusing(tc.status, tc.body))
			_, err := newClientFor(t, wireOf(tc.api), url, modelOf(models.ModelFacts{}), WithRetry(Retry{})).Stream(context.Background(), hello())
			modelErr := asModelError(t, err)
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
	const tooBig = `{"error":{"message":"The request is bigger than we take","code":"Request_Too_Big","type":"invalid_request_error"}}`
	for _, tc := range []struct {
		name, body string
		phrases    []string
		want       bool
	}{
		{"none", tooBig, nil, false},
		{"message", tooBig, []string{"bigger than we take"}, true},
		{"code", tooBig, []string{" REQUEST_too_big "}, true},
		{"the defaults still apply beside it", `{"error":{"message":"prompt is too long"}}`, []string{"x"}, true},
	} {
		url, _ := playing(t, refusing(http.StatusBadRequest, tc.body))
		_, err := chatClientAt(t, url, WithClassifier(phraseClassifier(tc.phrases...))).Stream(context.Background(), hello())
		if got := asModelError(t, err).Overflow; got != tc.want {
			t.Errorf("%s: Overflow = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// An error in the middle of a stream is judged as a refusal is: by the names a
// provider gives an overflow, and by the names a team adds.
func TestAStreamErrorNamesOverflow(t *testing.T) {
	for _, tc := range []struct {
		api   apiKind
		event string
		opts  []Option
	}{
		{APIResponses, `{"type":"error","code":"context_length_exceeded","message":"Input is too large"}`, nil},
		{APIResponses, `{"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"too much"}}}`, nil},
		{APIAnthropicMessages, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long"}}`, nil},
		{APIResponses, `{"type":"error","code":"too_much_context","message":"nope"}`, []Option{WithClassifier(phraseClassifier("too_much_context"))}},
	} {
		_, err := collectEvents(t, streamOf(t, wireOf(tc.api), hello(), []string{tc.event}, tc.opts...))
		if !asModelError(t, err).ContextOverflow() {
			t.Errorf("%s: err = %v, want an overflow", tc.event, err)
		}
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
	refused := Failure{Status: 500, Message: "maximum context length is 8192 tokens"}
	if got := newError(refused, DefaultClassifier(refused)).ContextLimit(); got != 0 {
		t.Errorf("an error that is no overflow names the limit %d", got)
	}
	var none *Error
	if none.ContextLimit() != 0 {
		t.Error("a nil error names a limit")
	}
}
