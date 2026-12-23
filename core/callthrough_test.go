package core

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A call made through call names the Tool that runs, with its own arguments,
// and goes back to the Model byte for byte.
func TestACallThroughCallIsOpenedAndGoesBackAsWritten(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ written, tool, arguments string }{
		"plain":               {`{"name":"crm.find","parameters":{"number":"C-1"}}`, "crm.find", `{"number":"C-1"}`},
		"spaces and order":    {"{ \"parameters\" : {\"a\": [1, 2], \"b\":\"\\u00e9\"} ,\n \"name\" : \"crm.find\" }", "crm.find", "{\"a\": [1, 2], \"b\":\"\\u00e9\"}"},
		"a recap beside":      {`{"name":"crm.find","parameters":{},"tool_call_recap":"look"}`, "crm.find", `{}`},
		"another member":      {`{"name":"crm.find","arguments":{"number":"C-1"}}`, "call", `{"name":"crm.find","arguments":{"number":"C-1"}}`},
		"members of the tool": {`{"name":"crm.find","number":"C-1"}`, "call", `{"name":"crm.find","number":"C-1"}`},
		"one member too many": {`{"name":"crm.find","parameters":{},"number":"C-1"}`, "call", `{"name":"crm.find","parameters":{},"number":"C-1"}`},
		"no arguments":        {`{"name":"skill.release"}`, "skill.release", `{}`},
		"null":                {`{"name":"skill.release","parameters":null}`, "skill.release", `{}`},
		"written as a string": {`{"name":"crm.find","parameters":"{\"number\":\"C-1\"}"}`, "crm.find", `{"number":"C-1"}`},
		"no tool":             {`{"parameters":{}}`, "call", `{"parameters":{}}`},
		"a list":              {`{"name":"crm.find","parameters":[1]}`, "call", `{"name":"crm.find","parameters":[1]}`},
		"call itself":         {`{"name":"call","parameters":{}}`, "call", `{"name":"call","parameters":{}}`},
		"not JSON":            {`{"name":"crm.find"`, "call", `{"name":"crm.find"`},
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
		through("c", `{"name":"orders.lookup","parameters":{}}`),
		through("bad", `{"parameters":{}}`),
		through("flat", `{"name":"orders.lookup","arguments":{"id":7}}`),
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
	if result := resultOf(t, model, 3, "flat"); result.Executed || !strings.Contains(result.SafeError, "arguments is not allowed; allowed: name, parameters") {
		t.Errorf("a call with its arguments under another name came to %+v", result)
	}
	for _, message := range model.requests[1] {
		for _, call := range message.ToolCalls {
			if tool, arguments := call.Written(); tool != models.CallToolName || string(arguments) != `{"name":"orders.lookup","parameters":{}}` {
				t.Errorf("the history holds %s %s", tool, arguments)
			}
		}
	}
}

// A Model writes the members in the order it is shown them, as declared or by
// the alphabet, and either way it names the Tool before it fills the arguments.
func TestCallNamesTheToolFirst(t *testing.T) {
	declared := string(throughTool{}.Spec().InputSchema)
	if name, parameters := strings.Index(declared, `"name":`), strings.Index(declared, `"parameters":`); name < 0 || parameters < name {
		t.Errorf("the schema declares %s, want name and then parameters", declared)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(declared), &schema); err != nil {
		t.Fatal(err)
	}
	if sorted := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(sorted, []string{"name", "parameters"}) {
		t.Errorf("by the alphabet the members are %q, want name first", sorted)
	}
}
