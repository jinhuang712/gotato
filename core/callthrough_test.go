package core

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A call made through call names the Tool that runs, with its own arguments,
// and goes back to the Model byte for byte.
func TestACallThroughCallIsOpenedAndGoesBackAsWritten(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ written, tool, arguments string }{
		"plain":               {`{"tool":"crm.find","arguments":{"number":"C-1"}}`, "crm.find", `{"number":"C-1"}`},
		"spaces and order":    {"{ \"arguments\" : {\"a\": [1, 2], \"b\":\"\\u00e9\"} ,\n \"tool\" : \"crm.find\" }", "crm.find", "{\"a\": [1, 2], \"b\":\"\\u00e9\"}"},
		"a member beside":     {`{"tool":"crm.find","arguments":{},"tool_call_recap":"look"}`, "crm.find", `{}`},
		"no arguments":        {`{"tool":"skill.release"}`, "skill.release", `{}`},
		"null":                {`{"tool":"skill.release","arguments":null}`, "skill.release", `{}`},
		"written as a string": {`{"tool":"crm.find","arguments":"{\"number\":\"C-1\"}"}`, "crm.find", `{"number":"C-1"}`},
		"no tool":             {`{"arguments":{}}`, "call", `{"arguments":{}}`},
		"a list":              {`{"tool":"crm.find","arguments":[1]}`, "call", `{"tool":"crm.find","arguments":[1]}`},
		"call itself":         {`{"tool":"call","arguments":{}}`, "call", `{"tool":"call","arguments":{}}`},
		"not JSON":            {`{"tool":"crm.find"`, "call", `{"tool":"crm.find"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := openCall(models.ToolCall{ID: "c", ToolID: models.CallToolName, Arguments: []byte(c.written)})
			if got.ToolID != c.tool || string(got.Arguments) != c.arguments {
				t.Errorf("opened = %s %s, want %s %s", got.ToolID, got.Arguments, c.tool, c.arguments)
			}
			if tool, arguments := got.Written(); tool != models.CallToolName || string(arguments) != c.written {
				t.Errorf("goes back as %s %s, want call %s", tool, arguments, c.written)
			}
		})
	}
}

// The Events, the checks and the Result of a call made through call are those
// of the Tool it names.
func TestACallThroughCallIsACallOfItsTool(t *testing.T) {
	t.Parallel()
	set, tools := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		through("c", `{"tool":"orders.lookup","arguments":{}}`),
		through("bad", `{"arguments":{}}`),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	started := map[models.ToolCallID]string{}
	for _, event := range runEvents(t, agent, "go") {
		if e, ok := event.(ToolStarted); ok {
			started[e.CallID] = e.ToolID
		}
	}
	if started["c"] != "orders.lookup" || tools["lookup"].runs.Load() != 1 {
		t.Errorf("tool_started names %v, and the tool ran %d times", started, tools["lookup"].runs.Load())
	}
	if result := resultOf(t, model, 2, "bad"); result.Executed || !strings.Contains(result.SafeError, "tool") {
		t.Errorf("a call that names no tool came to %+v", result)
	}
	for _, message := range model.requests[1] {
		for _, call := range message.ToolCalls {
			if tool, arguments := call.Written(); tool != models.CallToolName || string(arguments) != `{"tool":"orders.lookup","arguments":{}}` {
				t.Errorf("the history holds %s %s", tool, arguments)
			}
		}
	}
}
