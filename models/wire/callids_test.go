package wire

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// foreignIDs are call IDs as providers write them, and as the first Sessions
// kept them.
var foreignIDs = []string{
	"toolu_01A",
	"functions.read:0", "functions_read_0",
	"call_7|fc_7",
	"echo|0", "echo|1",
	"chatcmpl-tool-" + strings.Repeat("0123456789abcdef", 4),
}

// sentIDs finds the ID of each call and of each Tool Result in a body, by the
// name its field has on the wire.
var sentIDs = map[apiKind]*regexp.Regexp{
	APIChatCompletions:   regexp.MustCompile(`"(?:id|tool_call_id)":"([^"]*)"`),
	APIResponses:         regexp.MustCompile(`"call_id":"([^"]*)"`),
	APIAnthropicMessages: regexp.MustCompile(`"(?:id|tool_use_id)":"([^"]*)"`),
	APIGemini:            regexp.MustCompile(`"id":"([^"]*)"`),
}

// A history written with one provider goes on with any other: a call and its
// Tool Result keep one ID that no other call has, and it is a plain name on
// each wire whose provider takes nothing else. The chat wire sends an ID back
// as it was written.
func TestTheCallIDsOfAnotherProviderAreSent(t *testing.T) {
	history := []models.Message{models.UserMessage("go")}
	for _, id := range foreignIDs {
		call := models.ToolCall{ID: models.ToolCallID(id), ToolID: "echo", Arguments: []byte(`{}`)}
		history = append(history, models.Message{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{call}}, textResult(call.ID, "done"))
	}
	for _, api := range wireAPIs {
		var calls, results []string
		for i, found := range sentIDs[api].FindAllStringSubmatch(encoded(t, api, history...), -1) {
			if i%2 == 0 {
				calls = append(calls, found[1])
			} else {
				results = append(results, found[1])
			}
		}
		if len(calls) != len(foreignIDs) || !slices.Equal(calls, results) {
			t.Fatalf("%s: calls %q, results %q", api, calls, results)
		}
		if distinct := slices.Compact(slices.Sorted(slices.Values(calls))); len(distinct) != len(calls) {
			t.Errorf("%s: two calls share an ID: %q", api, calls)
		}
		if calls[0] != "toolu_01A" || calls[2] != "functions_read_0" || calls[3] != "call_7" {
			t.Errorf("%s: a plain ID was changed: %q", api, calls)
		}
		if api == APIChatCompletions {
			if !slices.Equal(calls[4:], foreignIDs[4:]) || calls[1] != foreignIDs[1] {
				t.Errorf("chat: an ID was changed: %q", calls)
			}
			continue
		}
		for _, id := range calls {
			if !isPlainName(id) {
				t.Errorf("%s: the ID %q is refused", api, id)
			}
		}
	}
}
