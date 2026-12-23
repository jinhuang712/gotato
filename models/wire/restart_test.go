package wire

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func chatText(text string) string {
	return `data: {"choices":[{"delta":{"content":"` + text + `"}}]}` + "\n\n"
}

const chatStop = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"

// The Message of a cut stream is fixed text: the read error can name a remote
// address, and stays on the cause.
func TestACutStreamsMessageDoesNotNameTheConnection(t *testing.T) {
	_, err := collectEvents(t, streamOf(t, ChatCompletions{}, hello(), textReply[APIChatCompletions][:1], WithRetry(Retry{})))
	failure := asModelError(t, err)
	if !failure.Retryable() || failure.Message != "stream interrupted" || strings.Contains(failure.Error(), "127.0.0.1") {
		t.Fatalf("err = %+v, want a retryable Error of fixed text with no address", failure)
	}
	if errors.Is(err, io.EOF) || errors.Unwrap(err) == nil {
		t.Fatalf("a cut stream must keep its read error as the cause, and must not be io.EOF: %v", errors.Unwrap(err))
	}
}

// opening is, per wire API, how a reply begins before any output: Gemini's
// begins with its output.
var opening = map[apiKind][]string{
	APIChatCompletions:   {roleChunk},
	APIResponses:         {`{"type":"response.created","response":{"id":"resp_1","status":"in_progress"}}`},
	APIAnthropicMessages: {`{"type":"message_start","message":{"usage":{"input_tokens":1}}}`},
	APIGemini:            nil,
}

// cuts are the ways a reply ends before its end: the connection drops, or the
// body closes cleanly between two events.
func cuts(t *testing.T, lines ...string) map[string]http.HandlerFunc {
	t.Helper()
	return map[string]http.HandlerFunc{"connection reset": cutting(lines...), "clean close": replying(t, lines...)}
}

// A reply cut before any event reached the caller is sent for again, and the
// caller sees one whole reply.
func TestAReplyCutBeforeOutputIsSentForAgain(t *testing.T) {
	for _, api := range wireAPIs {
		for began, lines := range map[string][]string{"nothing sent": nil, "begun": opening[api]} {
			for name, cut := range cuts(t, lines...) {
				t.Run(string(api)+"/"+began+"/"+name, func(t *testing.T) {
					url, calls := playing(t, cut, replying(t, textReply[api]...))
					events, err := collectEvents(t, open(t, context.Background(), newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})), hello()))
					if err != nil || textOf(events) != "ok" || events[len(events)-1].Kind != models.ModelEventKindDone || calls.Load() != 2 {
						t.Fatalf("events = %+v, err = %v after %d requests", events, err, calls.Load())
					}
				})
			}
		}
	}
}

// With output already delivered, and nobody to drop it, the cut is the
// retryable interruption on every wire, worded the same: the request is not
// sent again, which would repeat the output.
func TestAReplyCutAfterOutputIsNotSentForAgain(t *testing.T) {
	for _, api := range wireAPIs {
		// The cut comes after the first text, which Anthropic sends in its
		// third event.
		lines := textReply[api][:1]
		if api == APIAnthropicMessages {
			lines = textReply[api][:3]
		}
		for name, cut := range cuts(t, lines...) {
			t.Run(string(api)+"/"+name, func(t *testing.T) {
				url, calls := playing(t, cut)
				events, err := collectEvents(t, open(t, context.Background(), newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})), hello()))
				if textOf(events) != "ok" || calls.Load() != 1 {
					t.Fatalf("text = %q after %d requests, want the output once", textOf(events), calls.Load())
				}
				if failure := asModelError(t, err); !failure.Retryable() || failure.Message != streamInterruptedMessage || !strings.Contains(failure.Error(), "stream interrupted") {
					t.Fatalf("err = %v, want a retryable interruption", err)
				}
			})
		}
	}
}

func TestStreamRestartStopsOnCancellation(t *testing.T) {
	dropped := make(chan struct{})
	url, _ := playing(t, func(w http.ResponseWriter, _ *http.Request) {
		defer close(dropped)
		dropConnection(w)
	})
	ctx, cancel := context.WithCancel(context.Background())
	stream := open(t, ctx, chatClientAt(t, url, WithRetry(Retry{Max: 5, Backoff: time.Hour, MaxWait: time.Hour})), hello())
	done := make(chan error, 1)
	go func() { _, err := stream.Recv(ctx); done <- err }()
	<-dropped // the stream is now waiting out the hour-long restart backoff
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a canceled context did not stop the restart backoff")
	}
}
