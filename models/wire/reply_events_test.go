package wire

import (
	"errors"
	"testing"
)

// An error in the middle of a stream always says something, whatever the
// provider left out: its message, or else its kind, or else its code.
func TestAnErrorOfAStreamAlwaysHasAText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		api   apiKind
		frame string
		want  Failure
	}{
		{"chat, no message", APIChatCompletions, `{"error":{"type":"server_error"}}`,
			Failure{Message: "Chat Completions stream error: server_error", Type: "server_error"}},
		{"responses failed, nothing", APIResponses, `{"type":"response.failed"}`,
			Failure{Message: "Responses response failed: no reason given"}},
		{"responses failed, code alone", APIResponses, `{"type":"response.failed","response":{"error":{"code":"server_error"}}}`,
			Failure{Message: "Responses response failed: server_error", Code: "server_error"}},
		{"responses error, nothing", APIResponses, `{"type":"error"}`,
			Failure{Message: "Responses stream error: no reason given"}},
		{"responses error, a number for its code", APIResponses, `{"type":"error","code":429,"message":"rate limit"}`,
			Failure{Message: "Responses stream error: rate limit", Code: "429"}},
		{"anthropic, no message", APIAnthropicMessages, `{"type":"error","error":{"type":"overloaded_error"}}`,
			Failure{Message: "Anthropic Messages stream error: overloaded_error", Type: "overloaded_error"}},
		{"anthropic, nothing", APIAnthropicMessages, `{"type":"error"}`,
			Failure{Message: "Anthropic Messages stream error: no reason given"}},
		{"gemini, no message", APIGemini, `{"error":{"code":503,"status":"UNAVAILABLE"}}`,
			Failure{Message: "Gemini stream error: UNAVAILABLE", Code: "503", Type: "UNAVAILABLE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := newDecoderFor(tc.api).Decode(SSEEvent{Data: tc.frame})
			failure, ok := errors.AsType[Failure](err)
			if !ok || failure.Message != tc.want.Message || failure.Code != tc.want.Code || failure.Type != tc.want.Type {
				t.Fatalf("err = %#v, want %#v", err, tc.want)
			}
		})
	}
}
