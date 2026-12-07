package wire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// sentTurns encodes messages for a model of facts and returns the request's
// messages, each as its role and the texts and kinds of its blocks joined.
func sentTurns(t *testing.T, facts models.ModelFacts, messages ...models.Message) []string {
	t.Helper()
	request, err := AnthropicMessages{}.Encode(Call{Model: modelOf(facts), Request: models.ModelRequest{Messages: messages}})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []struct {
			Role    string           `json:"role"`
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatal(err)
	}
	var turns []string
	for _, m := range body.Messages {
		var blocks []string
		for _, b := range m.Content {
			if text, ok := b["text"].(string); ok {
				blocks = append(blocks, text)
			} else {
				blocks = append(blocks, "<"+b["type"].(string)+">")
			}
		}
		turns = append(turns, m.Role+": "+strings.Join(blocks, " | "))
	}
	return turns
}

func notice(text string) models.Message {
	return models.Message{Role: models.RoleNotice, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}}
}

func assistant(text string) models.Message {
	return models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}}
}

// A notice goes to a model that takes a system message in mid-conversation as
// one, where the provider's rule of placement lets it: right after a user turn
// or a Tool Result, and last or before a reply. Anywhere else, and to any
// other model, it is text in the user turn beside it.
func TestANoticeIsASystemMessageWhereTheModelAndItsPlaceTakeOne(t *testing.T) {
	takes := models.ModelFacts{MidSystem: true}
	call := models.ToolCall{ID: "c1", ToolID: "run", Arguments: json.RawMessage(`{}`)}
	calls := models.Message{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{call}}
	result := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c1", Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "done"}}}}
	for _, tc := range []struct {
		name     string
		facts    models.ModelFacts
		messages []models.Message
		want     []string
	}{
		{"after a prompt, last", takes,
			[]models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>")},
			[]string{"user: hi", "system: <system:a>one</system:a>"}},
		{"after a prompt, before a reply", takes,
			[]models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>"), assistant("hello"), models.UserMessage("more")},
			[]string{"user: hi", "system: <system:a>one</system:a>", "assistant: hello", "user: more"}},
		{"after a Tool Result", takes,
			[]models.Message{models.UserMessage("hi"), calls, result, notice("<system:a>one</system:a>")},
			[]string{"user: hi", "assistant: <tool_use>", "user: <tool_result>", "system: <system:a>one</system:a>"}},
		{"two in a row are one system message", takes,
			[]models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>"), notice("<system:b>two</system:b>")},
			[]string{"user: hi", "system: <system:a>one</system:a> | <system:b>two</system:b>"}},
		{"after a reply it is text in the user turn", takes,
			[]models.Message{models.UserMessage("hi"), assistant("hel"), notice("<system:a>one</system:a>"), models.UserMessage("more")},
			[]string{"user: hi", "assistant: hel", "user: <system:a>one</system:a> | more"}},
		{"before a user message it is text in the user turn", takes,
			[]models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>"), models.UserMessage("more")},
			[]string{"user: hi | <system:a>one</system:a> | more"}},
		{"two in a row before a user message are both text", takes,
			[]models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>"), notice("<system:b>two</system:b>"), models.UserMessage("more")},
			[]string{"user: hi | <system:a>one</system:a> | <system:b>two</system:b> | more"}},
		{"first, it is text", takes,
			[]models.Message{notice("<system:a>one</system:a>")},
			[]string{"user: <system:a>one</system:a>"}},
		{"a model that states no such fact gets text", models.ModelFacts{},
			[]models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>")},
			[]string{"user: hi | <system:a>one</system:a>"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sentTurns(t, tc.facts, tc.messages...)
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("sent\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// A notice keeps the form it was sent in as the conversation grows: the
// request that follows a reply holds the bytes of the one before it up to
// that reply, so the cache and the reasoning bound to them hold.
func TestANoticeKeepsItsFormAsTheConversationGrows(t *testing.T) {
	takes := models.ModelFacts{MidSystem: true}
	first := []models.Message{models.UserMessage("hi"), notice("<system:a>one</system:a>")}
	grown := append(append([]models.Message{}, first...), assistant("hello"), models.UserMessage("more"), notice("<system:b>two</system:b>"))
	before, after := sentTurns(t, takes, first...), sentTurns(t, takes, grown...)
	for i, turn := range before {
		if after[i] != turn {
			t.Errorf("turn %d was sent as %q and is now %q", i, turn, after[i])
		}
	}
}
