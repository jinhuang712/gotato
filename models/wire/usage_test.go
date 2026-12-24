package wire

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// Every wire reports usage as models.Usage promises it, whatever its provider
// leaves out or counts beside the input.
func TestUsageKeepsItsPromiseOnEveryWire(t *testing.T) {
	for api, frames := range map[apiKind][]string{
		APIChatCompletions: {`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":3,` +
			`"prompt_cache_hit_tokens":8,"cache_creation_input_tokens":5}}`, `[DONE]`},
		APIResponses: {`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":10,"output_tokens":3,` +
			`"input_tokens_details":{"cached_tokens":8,"cache_write_tokens":5}}}}`},
		APIAnthropicMessages: {`{"type":"message_start","message":{"usage":{"input_tokens":0,"cache_read_input_tokens":8,"cache_creation_input_tokens":2}}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`, `{"type":"message_stop"}`},
		APIGemini: {`{"candidates":[{"content":{},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":8,"candidatesTokenCount":1,"thoughtsTokenCount":2}}`},
	} {
		want := models.Usage{InputTokens: 10, OutputTokens: 3, TotalTokens: 13, CacheReadTokens: 8, CacheWriteTokens: 2}
		if api == APIGemini {
			want.CacheWriteTokens = 0 // Gemini names no writes.
		}
		events, _, err := decodeAll(t, newDecoderFor(api), frames)
		if err != nil || events[len(events)-1].Usage != want {
			t.Errorf("%s: usage = %+v, err = %v, want %+v", api, events[len(events)-1].Usage, err, want)
		}
	}
}
