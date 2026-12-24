package wire

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// decodeAll feeds the data lines of a script to a Decoder as events, then the
// End event, and returns what the Decoder said at the End.
func decodeAll(t *testing.T, decoder Decoder, lines []string) (events []models.ModelEvent, done bool, err error) {
	t.Helper()
	for _, line := range lines {
		var got []models.ModelEvent
		got, done, err = decoder.Decode(SSEEvent{Data: line})
		events = append(events, got...)
		if err != nil || done {
			return events, done, err
		}
	}
	got, done, err := decoder.Decode(SSEEvent{End: true})
	return append(events, got...), done, err
}

func newDecoderFor(api apiKind) Decoder {
	switch api {
	case APIResponses:
		return newResponsesDecoder(wireNames{})
	case APIAnthropicMessages:
		return newAnthropicDecoder(wireNames{}, "")
	case APIGemini:
		return newGeminiDecoder(wireNames{})
	}
	return newChatDecoder(wireNames{})
}

// A chat reply that ends after a finish_reason, with no [DONE], is complete:
// the End event completes it, and the Done event is yielded there.
func TestChatDecodeEndCompletesAfterAFinishReasonWithoutDONE(t *testing.T) {
	lines := textReply[APIChatCompletions]
	events, done, err := decodeAll(t, newChatDecoder(wireNames{}), lines[:len(lines)-1]) // no [DONE]
	if err != nil || !done {
		t.Fatalf("done = %v, err = %v", done, err)
	}
	if events[len(events)-1].Kind != models.ModelEventKindDone || events[len(events)-1].StopReason != models.StopReasonEndTurn || textOf(events) != "ok" {
		t.Fatalf("events = %+v", events)
	}
	// With [DONE] it is complete before the End, and the End is never sent.
	decoder := newChatDecoder(wireNames{})
	events, done, err = decodeAll(t, decoder, lines)
	if err != nil || !done || events[len(events)-1].Kind != models.ModelEventKindDone {
		t.Fatalf("with [DONE]: done = %v, err = %v, events = %+v", done, err, events)
	}
}

// Without a finish_reason the chat End says nothing: the reply is cut.
func TestChatDecodeEndWithoutAFinishReasonIsACut(t *testing.T) {
	events, done, err := decodeAll(t, newChatDecoder(wireNames{}), textReply[APIChatCompletions][:1])
	if err != nil || done {
		t.Fatalf("done = %v, err = %v", done, err)
	}
	if textOf(events) != "ok" {
		t.Fatalf("events = %+v", events)
	}
	if _, done, err := newChatDecoder(wireNames{}).Decode(SSEEvent{End: true}); done || err != nil {
		t.Fatalf("End alone: done = %v, err = %v", done, err)
	}
}

// The Responses and Anthropic replies each have a terminal event of their own;
// the End before it is a cut, and the decoder neither completes nor fails.
func TestOtherWiresTreatEndBeforeTheirTerminalEventAsACut(t *testing.T) {
	for _, api := range []apiKind{APIResponses, APIAnthropicMessages} {
		lines := textReply[api]
		_, done, err := decodeAll(t, newDecoderFor(api), lines[:len(lines)-1])
		if done || err != nil {
			t.Errorf("%s: End before the terminal event: done = %v, err = %v", api, done, err)
		}
		_, done, err = decodeAll(t, newDecoderFor(api), lines)
		if !done || err != nil {
			t.Errorf("%s: the whole reply: done = %v, err = %v", api, done, err)
		}
	}
}

// Through the stream loop: a chat reply with no [DONE] after its finish reason
// completes with no restart.
func TestAChatReplyWithoutDONECompletesWithoutARestart(t *testing.T) {
	url, calls := playing(t, replying(t, textReply[APIChatCompletions][:2]...))
	events, err := collectEvents(t, open(t, context.Background(), chatClientAt(t, url), hello()))
	if err != nil || textOf(events) != "ok" || events[len(events)-1].Kind != models.ModelEventKindDone || calls.Load() != 1 {
		t.Fatalf("text = %q, err = %v, calls = %d", textOf(events), err, calls.Load())
	}
}

// A refusal is what the model answered, on each wire that tells it apart from
// the text and also when the provider sends it only with the finished item.
func TestARefusalIsText(t *testing.T) {
	for name, tc := range map[string]struct {
		api   apiKind
		frame string
	}{
		"chat":                     {APIChatCompletions, `{"choices":[{"delta":{"content":null,"refusal":"no"}}]}`},
		"responses, as it streams": {APIResponses, `{"type":"response.refusal.delta","output_index":0,"delta":"no"}`},
		"responses, with the item": {APIResponses,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","content":[{"type":"refusal","refusal":"no"}]}}`},
	} {
		events, _, err := decodeAll(t, newDecoderFor(tc.api), []string{tc.frame})
		if err != nil || textOf(events) != "no" {
			t.Errorf("%s: text = %q, err = %v, want the refusal", name, textOf(events), err)
		}
	}
}
