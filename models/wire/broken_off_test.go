package wire

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// brokenOff are replies that a provider broke off, by the API and by what it
// said: some text, then the word for why, with what was used.
var brokenOff = map[apiKind]map[string][]string{
	APIChatCompletions: {
		"content_filter": {`{"choices":[{"delta":{"content":"par"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"content_filter"}]}`, `{"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2}}`, `[DONE]`},
		"brand_new": {`{"choices":[{"delta":{"content":"par"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"brand_new"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`, `[DONE]`},
	},
	APIResponses: {
		"content_filter": {`{"type":"response.output_text.delta","output_index":0,"delta":"par"}`,
			`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"usage":{"input_tokens":5,"output_tokens":2}}}`},
		"queued": {`{"type":"response.output_text.delta","output_index":0,"delta":"par"}`,
			`{"type":"response.completed","response":{"status":"queued","usage":{"input_tokens":5,"output_tokens":2}}}`},
		"the model failed": {`{"type":"response.output_text.delta","output_index":0,"delta":"par"}`,
			`{"type":"response.completed","response":{"status":"failed","error":{"code":"bad_output","message":"the model failed"},"usage":{"input_tokens":5,"output_tokens":2}}}`},
	},
	APIAnthropicMessages: {
		"refusal":    anthropicBrokenOff("refusal"),
		"pause_turn": anthropicBrokenOff("pause_turn"),
	},
	APIGemini: {
		"MALFORMED_FUNCTION_CALL": geminiBrokenOff("MALFORMED_FUNCTION_CALL"),
		"SAFETY":                  geminiBrokenOff("SAFETY"),
		"BRAND_NEW":               geminiBrokenOff("BRAND_NEW"),
	},
}

func anthropicBrokenOff(word string) []string {
	return []string{
		`{"type":"message_start","message":{"usage":{"input_tokens":5}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"par"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"` + word + `"},"usage":{"output_tokens":2}}`,
		`{"type":"message_stop"}`,
	}
}

func geminiBrokenOff(word string) []string {
	return []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"par"}]}}]}`,
		`{"candidates":[{"content":{},"finishReason":"` + word + `"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2}}`,
	}
}

// A reply that its provider broke off is a failure on every wire, whether or
// not we know the word it gave: what came is no answer. The failure says the
// word, and what the reply used is told before it.
func TestAReplyTheProviderBrokeOffIsAFailure(t *testing.T) {
	for api, replies := range brokenOff {
		for word, frames := range replies {
			t.Run(string(api)+"/"+word, func(t *testing.T) {
				url, calls := playing(t, replying(t, frames...))
				events, err := collectEvents(t, open(t, context.Background(), newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})), hello()))
				failure := asModelError(t, err)
				if failure.Retryable() || !strings.Contains(failure.Public(), word) || calls.Load() != 1 {
					t.Fatalf("err = %v after %d requests, want one failure for good that says %q", err, calls.Load(), word)
				}
				last := events[len(events)-1]
				if textOf(events) != "par" || last.Kind != models.ModelEventKindUsage || last.Usage.InputTokens != 5 || last.Usage.OutputTokens != 2 {
					t.Fatalf("events = %+v, want the text and then what was used", events)
				}
			})
		}
	}
}

// A wire that tells its calls at the end of a reply tells none of a reply that
// was broken off: nobody may run them.
func TestTheCallsOfABrokenOffReplyAreNotTold(t *testing.T) {
	for api, frames := range map[apiKind][]string{
		APIChatCompletions: {
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"echo","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"content_filter"}]}`, `[DONE]`},
		APIResponses: {
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"echo"}}`,
			`{"type":"response.function_call_arguments.done","output_index":0,"arguments":"{}"}`,
			`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"content_filter"}}}`},
	} {
		events, _, err := decodeAll(t, newDecoderFor(api), frames)
		if _, failed := errors.AsType[Failure](err); !failed {
			t.Errorf("%s: err = %v, want a Failure", api, err)
		}
		for _, event := range events {
			if event.Kind == models.ModelEventKindToolCall {
				t.Errorf("%s: a call of the broken reply was told: %+v", api, event.ToolCall)
			}
		}
	}
}

// passingErrors is, per wire, an error the provider tells inside a stream and
// says may pass.
var passingErrors = map[apiKind]string{
	APIChatCompletions:   `{"error":{"type":"server_error","message":"busy"}}`,
	APIResponses:         `{"type":"response.failed","response":{"error":{"code":"server_error","message":"busy"}}}`,
	APIAnthropicMessages: `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`,
	APIGemini:            `{"error":{"code":503,"status":"UNAVAILABLE","message":"busy"}}`,
}

// An error that may pass is sent again wherever the provider tells it: a
// stream that began with it is no different from a refusal or a cut.
func TestAPassingErrorInAStreamIsSentAgain(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			url, calls := playing(t, replying(t, append(opening[api], passingErrors[api])...), replying(t, textReply[api]...))
			events, err := collectEvents(t, open(t, context.Background(), newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})), hello()))
			if err != nil || textOf(events) != "ok" || calls.Load() != 2 {
				t.Fatalf("text = %q, err = %v after %d requests, want the second reply", textOf(events), err, calls.Load())
			}
		})
	}
}

// A provider that tells what a reply used and that it failed in one event has
// both told, in that order, before the request is sent again. What was used is
// no output, so it does not keep the request from being sent again.
func TestWhatABrokenOffReplyUsedIsToldBeforeTheNext(t *testing.T) {
	failed := `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"busy"},"usage":{"input_tokens":5,"output_tokens":2}}}`
	url, calls := playing(t, replying(t, failed), replying(t, textReply[APIResponses]...))
	events, err := collectEvents(t, open(t, context.Background(), newClientFor(t, wireOf(APIResponses), url, modelOf(models.ModelFacts{})), hello()))
	if err != nil || textOf(events) != "ok" || calls.Load() != 2 {
		t.Fatalf("text = %q, err = %v after %d requests, want the second reply", textOf(events), err, calls.Load())
	}
	if first := events[0]; first.Kind != models.ModelEventKindUsage || first.Usage.InputTokens != 5 || first.Usage.OutputTokens != 2 {
		t.Fatalf("the first event is %+v, want what the first reply used", first)
	}
}

// Text that was delivered is dropped only by a caller that listens, so an error
// after it is sent again for that caller alone.
func TestAPassingErrorAfterTextIsSentAgainForWhoListens(t *testing.T) {
	for _, api := range wireAPIs {
		lines := textReply[api][:1]
		if api == APIAnthropicMessages {
			lines = textReply[api][:3]
		}
		broken := append(append([]string{}, lines...), passingErrors[api])
		for listens, requests := range map[bool]int32{false: 1, true: 2} {
			url, calls := playing(t, replying(t, broken...), replying(t, textReply[api]...))
			ctx, told := context.Background(), 0
			if listens {
				ctx = models.WithModelRetryReporter(ctx, func(models.ModelRetry) { told++ })
			}
			_, err := collectEvents(t, open(t, ctx, newClientFor(t, wireOf(api), url, modelOf(models.ModelFacts{})), hello()))
			if (err == nil) != listens || calls.Load() != requests || (told == 1) != listens {
				t.Errorf("%s, listens %v: err = %v after %d requests, told %d times", api, listens, err, calls.Load(), told)
			}
			if !listens && !asModelError(t, err).Retryable() {
				t.Errorf("%s: err = %v, want it retryable for the caller", api, err)
			}
		}
	}
}

// A call that the output limit cut off is told as it came on every wire, so a
// Session refuses it and the model makes it again. One wire that dropped the
// call would leave the model to think that it was made.
func TestACallTheOutputLimitCutOffIsToldAsItCame(t *testing.T) {
	const cut = `{"path":"a.go","content":"pack`
	for api, frames := range map[apiKind][]string{
		APIChatCompletions: {
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"write","arguments":"{\"path\":\"a.go\",\"content\":\"pack"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"length"}]}`, `[DONE]`},
		APIResponses: {
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"write"}}`,
			`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"path\":\"a.go\",\"content\":\"pack"}`,
			`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`},
		APIAnthropicMessages: {
			`{"type":"message_start","message":{"usage":{}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c1","name":"write"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a.go\",\"content\":\"pack"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`,
			`{"type":"message_stop"}`},
	} {
		events, done, err := decodeAll(t, newDecoderFor(api), frames)
		if err != nil || !done || events[len(events)-1].StopReason != models.StopReasonMaxTokens {
			t.Errorf("%s: done = %v, err = %v, events = %+v", api, done, err, events)
		}
		var told []string
		for _, event := range events {
			if event.Kind == models.ModelEventKindToolCall {
				told = append(told, string(event.ToolCall.ID)+" "+string(event.ToolCall.Arguments))
			}
		}
		if len(told) != 1 || told[0] != "c1 "+cut {
			t.Errorf("%s: calls = %q, want the one call as it came", api, told)
		}
	}
}

// A call that takes no arguments comes with nothing, with null or with {}, by
// the provider, and it is a call with {} in the reply.
func TestACallThatTakesNoArgumentsHasAnObject(t *testing.T) {
	for api, frames := range map[apiKind][]string{
		APIChatCompletions: {
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"now","arguments":""}},{"index":1,"id":"c2","function":{"name":"now","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, `[DONE]`},
		APIResponses: {
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"now","arguments":""}}`,
			`{"type":"response.completed","response":{"status":"completed"}}`},
		APIAnthropicMessages: {
			`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c1","name":"now"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, `{"type":"message_stop"}`},
		APIGemini: {
			`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"now","args":null}},{"functionCall":{"name":"now"}}]},"finishReason":"STOP"}]}`},
	} {
		calls := replyOf(t, newDecoderFor(api), frames).ToolCalls
		if len(calls) == 0 {
			t.Errorf("%s: the reply has no call", api)
		}
		for _, call := range calls {
			if string(call.Arguments) != "{}" {
				t.Errorf("%s: the arguments of %s are %q, want {}", api, call.ID, call.Arguments)
			}
		}
	}
}

// A call that the output limit cut off before it had an ID and a name is left
// out, since nobody can answer it, and what came before it stays. In a whole
// reply such a call is a failure of the protocol.
func TestACallCutOffBeforeItsNameIsLeftOut(t *testing.T) {
	for api, frames := range map[apiKind]struct {
		reply      []string
		cut, whole string
	}{
		APIChatCompletions: {
			[]string{`{"choices":[{"delta":{"content":"par","tool_calls":[{"index":0,"id":"c1","function":{"arguments":""}}]}}]}`},
			`{"choices":[{"delta":{},"finish_reason":"length"}]}`, `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`},
		APIResponses: {
			[]string{`{"type":"response.output_text.delta","output_index":0,"delta":"par"}`, `{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_1"}}`},
			`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`, `{"type":"response.completed","response":{"status":"completed"}}`},
	} {
		reply := replyOf(t, newDecoderFor(api), append(slices.Clone(frames.reply), frames.cut))
		if models.TextOf(reply) != "par" || len(reply.ToolCalls) != 0 || reply.StopReason != models.StopReasonMaxTokens {
			t.Errorf("%s: the reply is %+v, want its text and no call", api, reply)
		}
		if _, _, err := decodeAll(t, newDecoderFor(api), append(slices.Clone(frames.reply), frames.whole)); !models.IsCode(err, models.CodeModelProtocolFailure) {
			t.Errorf("%s: err = %v, want a model_protocol_failure", api, err)
		}
	}
}

// A proxy may end an Anthropic reply with calls whose blocks it never closed.
// Each is told in the order of its block, by the rule of every wire: a call that
// cannot be named fails the reply, unless the output limit cut it off. A call
// lost in silence would end the Run with an empty answer.
func TestAnAnthropicCallWhoseBlockNeverClosesIsTold(t *testing.T) {
	for name, tc := range map[string]struct {
		first, stop string
		calls       []string
		fails       bool
	}{
		"both named":           {`"id":"c2","name":"read"`, "tool_use", []string{"c2", "c7"}, false},
		"one without a name":   {`"id":"c2"`, "tool_use", nil, true},
		"cut off by the limit": {`"id":"c2"`, "max_tokens", []string{"c7"}, false},
	} {
		events, _, err := decodeAll(t, newDecoderFor(APIAnthropicMessages), []string{
			`{"type":"content_block_start","index":7,"content_block":{"type":"tool_use","id":"c7","name":"write"}}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use",` + tc.first + `}}`,
			`{"type":"message_delta","delta":{"stop_reason":"` + tc.stop + `"}}`, `{"type":"message_stop"}`,
		})
		var calls []string
		for _, event := range events {
			if event.Kind == models.ModelEventKindToolCall {
				calls = append(calls, string(event.ToolCall.ID))
			}
		}
		if models.IsCode(err, models.CodeModelProtocolFailure) != tc.fails || !slices.Equal(calls, tc.calls) {
			t.Errorf("%s: calls = %v, err = %v, want %v", name, calls, err, tc.calls)
		}
	}
}
