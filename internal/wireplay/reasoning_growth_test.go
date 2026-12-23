package wireplay

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// conversationShape is how a wire API writes a conversation in a request.
type conversationShape struct {
	// field holds the messages or items, and blocks the pieces of one, or is
	// empty when a message is one piece.
	field, blocks string
	// reasoning marks a piece that carries the model's reasoning, in the wire
	// API's own form: a thinking block, a reasoning item, a reasoning_content
	// field.
	reasoning []string
	// roundOnly is set when the provider takes back the reasoning of the
	// current Round alone.
	roundOnly bool
}

var conversationShapes = map[string]conversationShape{
	wiretest.APIAnthropic: {"messages", "content", []string{thinks, `"type":"redacted_thinking"`}, true},
	wiretest.APIResponses: {"input", "", []string{`"type":"reasoning"`}, true},
	wiretest.APIChat:      {"messages", "", []string{`"reasoning_content":"`}, false},
	wiretest.APIGemini:    {"contents", "parts", []string{`"thought":true`}, false},
}

// elements returns the pieces of a request's conversation as JSON, each with
// the role of its message, without the cache_control marks, which move to the
// end by design.
func (s conversationShape) elements(t *testing.T, body map[string]any) []string {
	t.Helper()
	var out []string
	messages, _ := body[s.field].([]any)
	for _, message := range messages {
		if s.blocks == "" {
			out = append(out, mustJSON(t, dropKey(message, "cache_control")))
			continue
		}
		fields, _ := message.(map[string]any)
		blocks, _ := fields[s.blocks].([]any)
		for _, block := range blocks {
			out = append(out, mustJSON(t, map[string]any{"role": fields["role"], "block": dropKey(block, "cache_control")}))
		}
	}
	return out
}

func dropKey(v any, key string) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, value := range x {
			if k != key {
				out[k] = dropKey(value, key)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = dropKey(x[i], key)
		}
		return out
	}
	return v
}

func (s conversationShape) reasons(element string) bool {
	return slices.ContainsFunc(s.reasoning, func(mark string) bool { return strings.Contains(element, mark) })
}

// thoughts counts the elements that carry reasoning.
func (s conversationShape) thoughts(elements []string) int {
	n := 0
	for _, element := range elements {
		if s.reasons(element) {
			n++
		}
	}
	return n
}

// afterItsRound is what the Client leaves of a Round's elements once a new
// Round begins, on a provider that takes the current Round's reasoning only:
// the thinking blocks and reasoning items are gone, and so is the ID of a
// Responses function call, which names the output its reasoning came with.
func (s conversationShape) afterItsRound(t *testing.T, elements []string) []string {
	t.Helper()
	if !s.roundOnly {
		return elements
	}
	var out []string
	for _, element := range elements {
		if s.reasons(element) {
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal([]byte(element), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["type"] == "function_call" {
			delete(fields, "id")
		}
		out = append(out, mustJSON(t, fields))
	}
	return out
}

func startsWith(elements, head []string) bool {
	return len(elements) > len(head) && slices.Equal(elements[:len(head)], head)
}

// checkInRound: inside a Round the earlier request's elements come first in the
// later one, byte for byte, reasoning included, and the reasoning is there.
func (s conversationShape) checkInRound(t *testing.T, before, after []string) {
	t.Helper()
	if !startsWith(after, before) {
		t.Fatal("inside a Round the earlier elements do not come first, byte for byte")
	}
	if s.thoughts(after) == 0 || s.thoughts(after[:len(before)]) != s.thoughts(before) {
		t.Error("the Round's reasoning is not replayed as it was")
	}
}

// checkNewRound: at a new Round the one change is that the earlier reasoning is
// gone, on a provider that takes the current Round's alone.
func (s conversationShape) checkNewRound(t *testing.T, before, after []string) {
	t.Helper()
	if want := s.afterItsRound(t, before); !startsWith(after, want) {
		t.Errorf("at a new Round the earlier elements, less their reasoning, do not come first\nwant: %v\n got: %v", want, after)
	}
	if s.roundOnly && s.thoughts(after) != 0 {
		t.Error("a new Round still sends reasoning of an earlier Round")
	}
	if !s.roundOnly && s.thoughts(after) < s.thoughts(before) {
		t.Error("reasoning left the request")
	}
}

// checkTheRestStays: everything but the conversation is the same bytes in both.
func (s conversationShape) checkTheRestStays(t *testing.T, before, after map[string]any) {
	t.Helper()
	for key, value := range before {
		if key == s.field {
			continue
		}
		if a, b := mustJSON(t, value), mustJSON(t, after[key]); a != b {
			t.Errorf("%q changed\nbefore: %.200s\n after: %.200s", key, a, b)
		}
	}
}

// TestARequestOnlyGrowsAtItsEndWithReasoning checks the Runtime's goal O3
// on the bytes the Client sends when the replies carry reasoning, with the
// reasoning as each wire API's fake signs it. One Session plays four Runs,
// three of them with a tool loop, and every pair of consecutive requests is
// compared:
//
//   - inside a Round (a tool loop), the earlier request's elements come first
//     in the later one, byte for byte, reasoning included, and the reasoning is
//     still there;
//   - at a new Round, on a provider that takes the current Round's reasoning
//     only (Anthropic, OpenAI), the one change is that the earlier reasoning
//     is gone: what is left of the earlier elements comes first, byte for byte,
//     and no reasoning is sent. DeepSeek's wire API takes all of it back, so its
//     pairs never change;
//   - everything else in the body (the instruction, the tool list, the options,
//     the cache_control marks on both) is the same bytes in every pair.
func TestARequestOnlyGrowsAtItsEndWithReasoning(t *testing.T) {
	for _, w := range fakeWires {
		t.Run(w.name, func(t *testing.T) {
			fake, client := newFake(t, w)
			session, _ := newSession(t, client)
			startsRound := map[int]bool{}
			for _, prompt := range []string{"use-tool", "hello", "use-tool", "use-tool"} {
				startsRound[len(fake.Requests())] = true
				result, err := session.Prompt(context.Background(), models.UserMessage(prompt+" [quirk:reasoning]"))
				if err != nil || result.Status != core.RunStatusCompleted {
					t.Fatalf("%q: %+v, %v", prompt, result, err)
				}
			}
			requests := fake.Requests()
			if len(requests) != 7 || len(startsRound) != 4 {
				t.Fatalf("%d requests in %d Rounds, want 7 in 4", len(requests), len(startsRound))
			}
			shape := conversationShapes[w.name]
			for n := 1; n < len(requests); n++ {
				t.Run(fmt.Sprintf("requests %d and %d", n, n+1), func(t *testing.T) {
					before, after := requests[n-1], requests[n]
					if before.Outcome != "ok" || after.Outcome != "ok" {
						t.Fatalf("outcomes %s, %s", before.Outcome, after.Outcome)
					}
					shape.checkTheRestStays(t, before.JSON, after.JSON)
					check := shape.checkInRound
					if startsRound[n] {
						check = shape.checkNewRound
					}
					check(t, shape.elements(t, before.JSON), shape.elements(t, after.JSON))
				})
			}
		})
	}
}
