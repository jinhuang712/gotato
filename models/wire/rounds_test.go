package wire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// reasoningPart is a reasoning Part as each wire API keeps it: its text, and
// the provider's own artifact where the wire API has one.
func reasoningPart(api apiKind, label string) models.ContentPart {
	part := models.ContentPart{Kind: models.ContentKindReasoning, Text: "think-" + label}
	switch api {
	case APIAnthropicMessages:
		part.Signature = []byte(`{"type":"thinking","thinking":"think-` + label + `","signature":"sig-` + label + `"}`)
	case APIResponses:
		part.Signature = []byte(`{"type":"reasoning","id":"rs_` + label + `","encrypted_content":"enc-` + label + `","summary":[]}`)
	case APIGemini:
		part.Signature = []byte(`{"thought":true,"text":"think-` + label + `","thoughtSignature":"sig-` + label + `"}`)
	}
	return part
}

// signedBy is messages with the artifacts of their replies as client keeps them.
func signedBy(client *Client, messages []models.Message) []models.Message {
	for _, message := range messages {
		for i := range message.Parts {
			message.Parts[i].Signature = client.writer.sealed(message.Parts[i].Signature)
		}
	}
	return messages
}

// sentReasoning is how a reasoning Part shows in an encoded request.
func sentReasoning(api apiKind, label string) string {
	switch api {
	case APIAnthropicMessages, APIGemini:
		return "sig-" + label
	case APIResponses:
		return "enc-" + label
	default:
		return "think-" + label
	}
}

// reasoned is a reply that thought first: its reasoning, its text and its
// calls.
func reasoned(api apiKind, label, text string, calls ...models.ToolCall) models.Message {
	message := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{reasoningPart(api, label)}, ToolCalls: calls}
	if text != "" {
		message.Parts = append(message.Parts, models.ContentPart{Kind: models.ContentKindText, Text: text})
	}
	return message
}

func echoCall(id string) models.ToolCall {
	return models.ToolCall{ID: models.ToolCallID(id), ToolID: "echo", Arguments: []byte(`{}`)}
}

// twoRounds is a history in its second Round's tool loop. The first Round, a
// tool call and its answer, came before the last user Message; the second
// Round's tool call after it.
func twoRounds(api apiKind) []models.Message {
	return []models.Message{
		models.UserMessage("q1"),
		reasoned(api, "r1", "", echoCall("c1")),
		echoResult("c1"),
		reasoned(api, "r2", "first answer"),
		models.UserMessage("q2"),
		reasoned(api, "r3", "", echoCall("c3")),
		echoResult("c3"),
	}
}

// sentTurn is the body of the request a Turn makes: an instruction, a tool and
// messages, with a cache breakpoint after each of the three.
func sentTurn(t *testing.T, api apiKind, facts models.ModelFacts, messages []models.Message) string {
	t.Helper()
	encoded, err := wireOf(api).Encode(Call{Model: modelOf(facts), Request: models.ModelRequest{
		SystemInstructions: "sys",
		Messages:           messages,
		Tools:              []models.ToolSpec{{ID: "echo", Name: "echo", InputSchema: []byte(`{"type":"object"}`)}},
		CacheBreakpoints: []models.CacheBreakpoint{
			{After: models.CacheAnchorAfterSystem},
			{After: models.CacheAnchorAfterTools},
			{After: models.CacheAnchorAfterMessage, Index: len(messages) - 1},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded.Body)
}

// Claude and OpenAI need back only the reasoning of the tool loop in
// progress. Sending every earlier Round's reasoning would keep it in the
// window, and on the bill, for as long as the conversation lives, which can be
// weeks. Only the replies after the last user Message keep their reasoning.
func TestRoundReasoningModelsSendOnlyTheCurrentRoundsReasoning(t *testing.T) {
	facts := models.ModelFacts{RoundReasoning: true}
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			body := sentTurn(t, api, facts, twoRounds(api))
			for _, earlier := range []string{"r1", "r2"} {
				if strings.Contains(body, sentReasoning(api, earlier)) {
					t.Errorf("a new Round still sends the earlier Round's reasoning %s:\n%s", earlier, body)
				}
			}
			if !strings.Contains(body, sentReasoning(api, "r3")) {
				t.Errorf("the current Round's tool loop lost its reasoning:\n%s", body)
			}
			if !strings.Contains(body, "first answer") {
				t.Errorf("the earlier Round's answer is gone:\n%s", body)
			}
			loop := sentTurn(t, api, facts, twoRounds(api)[:3])
			if !strings.Contains(loop, sentReasoning(api, "r1")) {
				t.Errorf("the first Round's tool loop lost its reasoning:\n%s", loop)
			}
		})
	}
}

// On Responses, an earlier Round's function call loses its item ID with its
// reasoning item, so no item names an output whose reasoning is gone.
func TestResponsesLeavesOutTheItemIDsOfEarlierRounds(t *testing.T) {
	messages := twoRounds(APIResponses)
	messages[1].ToolCalls = []models.ToolCall{{ID: "c1", ToolID: "echo", Arguments: []byte(`{}`), Signature: []byte("fc_1")}}
	messages[5].ToolCalls = []models.ToolCall{{ID: "c3", ToolID: "echo", Arguments: []byte(`{}`), Signature: []byte("fc_3")}}
	openai := sentTurn(t, APIResponses, models.ModelFacts{RoundReasoning: true}, messages)
	if strings.Contains(openai, "fc_1") || !strings.Contains(openai, `"call_id":"c1"`) {
		t.Errorf("the earlier Round's call keeps its item ID, or lost its call:\n%s", openai)
	}
	if !strings.Contains(openai, "fc_3") {
		t.Errorf("the current Round's call lost its item ID:\n%s", openai)
	}
	if other := sentTurn(t, APIResponses, models.ModelFacts{}, messages); !strings.Contains(other, "fc_1") {
		t.Errorf("a model that takes all reasoning lost an item ID:\n%s", other)
	}
}

// DeepSeek refuses a request that leaves out any earlier reasoning_content
// once tools are in play, and any model whose facts say nothing may do the
// same. A model with no stated facts gets every reasoning artifact back, and
// no field or header the Client adds only for a stated fact.
func TestAModelWithNoStatedFactsGetsEveryReasoningAndNothingElse(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			body := sentTurn(t, api, models.ModelFacts{}, twoRounds(api))
			for _, label := range []string{"r1", "r2", "r3"} {
				if !strings.Contains(body, sentReasoning(api, label)) {
					t.Errorf("reasoning %s is missing:\n%s", label, body)
				}
			}
			fields := topLevel(t, body)
			for _, field := range []string{"thinking", "prompt_cache_options", "prompt_cache_retention"} {
				if _, ok := fields[field]; ok {
					t.Errorf("the request carries %s:\n%s", field, body)
				}
			}
			if strings.Contains(body, `"ttl"`) {
				t.Errorf("the request carries a cache ttl:\n%s", body)
			}
		})
	}
}

// A model whose facts say ThinkingBinding checks the prefix a thinking block
// was written under, so a provider that takes the question is asked to drop a
// block whose prefix changed instead of refusing the request. block_binding
// lives in the thinking object, and "adaptive" is its default, so it changes
// nothing else. A model without the fact gets no thinking object: "adaptive"
// would turn thinking on for a model that does not take it. Neither does a
// provider that is not known to take the question: it may refuse every request
// that holds it.
func TestAnthropicIsAskedToDropThinkingOnlyWhereItCan(t *testing.T) {
	const binding = `{"type":"adaptive","block_binding":{"prefix_mismatch_behavior":"drop_block"}}`
	asking := AnthropicMessages{DropMismatched: true}
	for _, tc := range []struct {
		wire  AnthropicMessages
		facts models.ModelFacts
		want  string
	}{
		{asking, models.ModelFacts{ThinkingBinding: true}, binding},
		{asking, models.ModelFacts{ThinkingBinding: true, RoundReasoning: true}, binding},
		{asking, models.ModelFacts{RoundReasoning: true}, ""},
		{asking, models.ModelFacts{}, ""},
		{AnthropicMessages{}, models.ModelFacts{ThinkingBinding: true}, ""},
	} {
		body, _, err := tc.wire.body(modelOf(tc.facts), models.ModelRequest{Messages: twoRounds(APIAnthropicMessages)})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(topLevel(t, string(body))["thinking"]); got != tc.want {
			t.Errorf("%+v, %+v: thinking = %q, want %q", tc.wire, tc.facts, got, tc.want)
		}
	}
}

// markedForTheCache reports whether the block of an Anthropic request that
// holds text carries a cache marker.
func markedForTheCache(t *testing.T, body, text string) bool {
	t.Helper()
	var request struct {
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatal(err)
	}
	for _, message := range request.Messages {
		for _, block := range message.Content {
			if block["text"] == text {
				return block["cache_control"] != nil
			}
		}
	}
	t.Fatalf("no block with text %q", text)
	return false
}

// Leaving the last Round's reasoning out changes the request from its first
// thinking block on, so the cache entry at the end of the last request no
// longer matches. A marker on the last user Message before the end keeps a
// match: the Round's start, whose prefix every request since has shared.
func TestAnthropicMarksTheRoundsStartForTheCache(t *testing.T) {
	claude := models.ModelFacts{RoundReasoning: true}
	inLoop := twoRounds(APIAnthropicMessages)
	newRound := inLoop[:5]
	if !markedForTheCache(t, sentTurn(t, APIAnthropicMessages, claude, newRound), "q1") {
		t.Error("the first request of a Round does not mark the start of the Round before it")
	}
	if !markedForTheCache(t, sentTurn(t, APIAnthropicMessages, claude, inLoop), "q2") {
		t.Error("a request in a tool loop does not mark the start of its Round")
	}
	if markedForTheCache(t, sentTurn(t, APIAnthropicMessages, models.ModelFacts{}, newRound), "q1") {
		t.Error("a model that takes all reasoning got a marker it does not need: its prefix only grows")
	}
}

// lastTurn is the last element of the conversation a request carries: its
// role, and the strings of its content, whatever the wire calls them.
func lastTurn(t *testing.T, api apiKind, body string) (role, text string) {
	t.Helper()
	conversation := map[apiKind]string{
		APIChatCompletions: "messages", APIResponses: "input", APIAnthropicMessages: "messages", APIGemini: "contents",
	}[api]
	type block struct {
		Text string `json:"text"`
	}
	var turns []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		Parts   []block         `json:"parts"`
	}
	if err := json.Unmarshal(topLevel(t, body)[conversation], &turns); err != nil {
		t.Fatalf("%s: %v\n%s", conversation, err, body)
	}
	last := turns[len(turns)-1]
	if json.Unmarshal(last.Content, &text) == nil {
		return last.Role, text
	}
	blocks := last.Parts
	if last.Content != nil {
		if err := json.Unmarshal(last.Content, &blocks); err != nil {
			t.Fatal(err)
		}
	}
	var texts []string
	for _, b := range blocks {
		if b.Text != "" {
			texts = append(texts, b.Text)
		}
	}
	return last.Role, strings.Join(texts, "\n")
}

// A notice reaches each wire as its text in a user turn, after the Tool Results
// or the reply it follows, so no request ends on a reply. It is not the user
// speaking: it starts no Round, and the reasoning of the Round in progress
// stays.
func TestANoticeIsTextInAUserTurnAndStartsNoRound(t *testing.T) {
	const told = `<system:order_update>Order 42 was delivered.</system:order_update>`
	facts := models.ModelFacts{RoundReasoning: true}
	for _, api := range wireAPIs {
		for _, tc := range []struct {
			name          string
			messages      []models.Message
			kept, dropped string
		}{
			{"after Tool Results", twoRounds(api), "r3", "r1"},
			{"after a reply", append(twoRounds(api)[:5], reasoned(api, "r4", "cut")), "r4", "r2"},
		} {
			t.Run(string(api)+", "+tc.name, func(t *testing.T) {
				body := sentTurn(t, api, facts, append(tc.messages, notice(told)))
				if role, text := lastTurn(t, api, body); role != "user" || text != told {
					t.Errorf("the request ends with %q by %q, want the notice in a user turn:\n%s", text, role, body)
				}
				if !strings.Contains(body, sentReasoning(api, tc.kept)) {
					t.Errorf("a notice started a Round: its reasoning is lost:\n%s", body)
				}
				if strings.Contains(body, sentReasoning(api, tc.dropped)) {
					t.Errorf("an earlier Round's reasoning came back:\n%s", body)
				}
			})
		}
	}
}
