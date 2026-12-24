package wire

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// encoded is the body one wire sends for a history.
func encoded(t *testing.T, api apiKind, messages ...models.Message) string {
	t.Helper()
	body, _, err := wireEncoders[api](modelOf(models.ModelFacts{}), models.ModelRequest{Messages: messages})
	if err != nil {
		t.Fatalf("%s: %v", api, err)
	}
	return string(body)
}

// readied is message as an encoder gets it, with the reasoning takes reports
// kept.
func readied(t *testing.T, message models.Message, takes func(models.ContentPart) bool) models.Message {
	t.Helper()
	ids, err := newWireNames(callIDs([]models.Message{message}), anyCallID)
	if err != nil {
		t.Fatal(err)
	}
	out, err := sendableMessage(message, ownForms{reasoning: takes}, ids)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A user's words, JSON and images go out on every wire.
func TestEveryWireSendsWhatAUserMayWrite(t *testing.T) {
	untyped := testImage
	untyped.MIMEType = ""
	for name, tc := range map[string]struct {
		part models.ContentPart
		want string
	}{
		"json":                  {models.ContentPart{Kind: models.ContentKindJSON, Text: `{"a":1}`}, `{\"a\":1}`},
		"image":                 {testImage, "iVBORw=="},
		"image without a type":  {untyped, "application/octet-stream"},
		"reasoning beside text": {models.ContentPart{Kind: models.ContentKindReasoning, Text: "never sent"}, "hello"},
	} {
		for _, api := range wireAPIs {
			body := encoded(t, api, models.Message{Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "hello"}, tc.part}})
			if !strings.Contains(body, tc.want) || strings.Contains(body, "never sent") {
				t.Errorf("%s, %s: want %s in %s", api, name, tc.want, body)
			}
		}
	}
}

// A Message with nothing to send leaves no trace, and a cache breakpoint after
// one that stays still falls on it.
func TestAMessageWithNothingToSendIsLeftOut(t *testing.T) {
	with := []models.Message{models.UserMessage("a"), {Role: models.RoleAssistant}, models.UserMessage(""), models.UserMessage("b")}
	without := []models.Message{with[0], with[3]}
	for _, api := range wireAPIs {
		if got, want := encoded(t, api, with...), encoded(t, api, without...); got != want {
			t.Errorf("%s: sent %s\nwant %s", api, got, want)
		}
	}
	body, _, err := AnthropicMessages{}.body(modelOf(models.ModelFacts{}), models.ModelRequest{Messages: with, CacheBreakpoints: []models.CacheBreakpoint{
		{After: models.CacheAnchorAfterMessage, Index: 1}, {After: models.CacheAnchorAfterMessage, Index: 3},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"cache_control":{"type":"ephemeral"},"text":"b","type":"text"}`; !strings.Contains(string(body), want) || len(cacheControls(t, string(body))) != 1 {
		t.Fatalf("body = %s, want the one marker on b", body)
	}
}

// No provider can tell which call a Tool Result without an ID answers, so no
// wire sends one.
func TestAToolResultWithNoCallIDIsRefused(t *testing.T) {
	for _, api := range wireAPIs {
		for name, result := range map[string]models.Message{"no ID": textResult("", "x"), "no ToolResult": {Role: models.RoleToolResult}} {
			if _, _, err := wireEncoders[api](modelOf(models.ModelFacts{}), models.ModelRequest{Messages: []models.Message{result}}); err == nil {
				t.Errorf("%s, %s: accepted, want a refusal", api, name)
			}
		}
	}
}

// The provider refuses a cache marker on thinking, so a marker after a reply
// goes on its last block that is none, and nowhere when it has none.
func TestACacheMarkerIsNeverOnThinking(t *testing.T) {
	thinking := reasoningPart(APIAnthropicMessages, "r1")
	text := models.ContentPart{Kind: models.ContentKindText, Text: "said"}
	for name, tc := range map[string]struct {
		parts []models.ContentPart
		want  int
	}{"thinking alone": {[]models.ContentPart{thinking}, 0}, "text before it": {[]models.ContentPart{text, thinking}, 1}} {
		body, _, err := AnthropicMessages{}.body(modelOf(models.ModelFacts{}), models.ModelRequest{
			Messages:         []models.Message{models.UserMessage("q"), {Role: models.RoleAssistant, Parts: tc.parts}},
			CacheBreakpoints: []models.CacheBreakpoint{{After: models.CacheAnchorAfterMessage, Index: 1}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(cacheControls(t, string(body))); got != tc.want {
			t.Errorf("%s: %d markers, want %d: %s", name, got, tc.want, body)
		}
		if strings.Contains(string(body), `{"cache_control":{"type":"ephemeral"},"signature"`) {
			t.Errorf("%s: a marker is on thinking: %s", name, body)
		}
	}
}
