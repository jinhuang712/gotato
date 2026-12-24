package wire

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A provider counts a reply that it breaks off. A caller that hears of the
// retry counts that itself; one that does not is told it with what the next
// reply used.
func TestWhatAReplacedReplyUsedIsCountedOnce(t *testing.T) {
	began := `{"type":"message_start","message":{"usage":{"input_tokens":100,"output_tokens":1}}}`
	overloaded := replying(t, began, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	whole := replying(t, began,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`, `{"type":"message_stop"}`)
	heard := models.WithModelRetryReporter(context.Background(), func(models.ModelRetry) {})
	for name, tc := range map[string]struct {
		ctx  context.Context
		want models.Usage
	}{
		"nobody listens":  {context.Background(), models.Usage{InputTokens: 300, OutputTokens: 9, TotalTokens: 309}},
		"a Session hears": {heard, models.Usage{InputTokens: 100, OutputTokens: 7, TotalTokens: 107}},
	} {
		t.Run(name, func(t *testing.T) {
			url, calls := playing(t, overloaded, cutting(began), whole)
			events, err := collectEvents(t, open(t, tc.ctx, newClientFor(t, wireOf(APIAnthropicMessages), url, modelOf(models.ModelFacts{})), hello()))
			if err != nil || calls.Load() != 3 {
				t.Fatalf("err = %v after %d requests", err, calls.Load())
			}
			var used models.Usage
			for _, event := range events {
				if event.Usage != (models.Usage{}) {
					used = event.Usage
				}
			}
			if used != tc.want {
				t.Errorf("the reply says it used %+v, want %+v", used, tc.want)
			}
		})
	}
}
