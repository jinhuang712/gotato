package wire

import (
	"bytes"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A call the Model made through call goes back as the function call with the
// bytes it wrote, on every wire, and not as the Tool that ran.
func TestAHistoryCallWithAnEnvelopeGoesBackAsCall(t *testing.T) {
	calls := map[string]models.ToolCall{
		"around the arguments": {
			ID: "call_1", ToolID: "crm.find", Arguments: []byte(`{"number":"C-1"}`),
			Envelope: models.CallEnvelope{Before: `{"name":"crm.find","parameters":`, After: `,"tool_call_recap":"look"}`},
		},
		"whole": {
			ID: "call_1", ToolID: "skill.release", Arguments: []byte(`{}`),
			Envelope: models.CallEnvelope{Before: `{"name":"skill.release"}`, Whole: true},
		},
	}
	for name, call := range calls {
		ran := []byte(`"name":"` + providerFunctionName(call.ToolID) + `"`)
		for _, api := range wireAPIs {
			t.Run(name+"/"+string(api), func(t *testing.T) {
				assistant := models.AssistantMessage("")
				assistant.ToolCalls = []models.ToolCall{call}
				body, _, err := wireEncoders[api](modelOf(models.ModelFacts{}), models.ModelRequest{
					Messages: []models.Message{models.UserMessage("go"), assistant, echoResult("call_1")},
				})
				if err != nil {
					t.Fatal(err)
				}
				_, written := call.Written()
				if got := replayedArguments(t, api, body); !slices.Equal(got, []string{string(written)}) {
					t.Errorf("arguments = %q, want %q", got, written)
				}
				if !bytes.Contains(body, []byte(`"name":"call"`)) || bytes.Contains(body, ran) {
					t.Errorf("the call is not sent under the name call: %s", body)
				}
			})
		}
	}
}
