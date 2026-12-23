package reftasks

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// playToolSearch plays the tool_search task from the request alone: the Tools
// and the Messages say what the Model knows, the steps of the Run what it has
// done.
func playToolSearch(request models.ModelRequest) testkit.Script {
	prompt, steps := lastRun(request.Messages)
	at := slices.IndexFunc(toolSearchPlans, func(plan toolSearchPlan) bool { return plan.prompt == prompt })
	if at < 0 {
		return testkit.Text("Noted.")
	}
	plan, run := toolSearchPlans[at], toolSearchRun{request: request, steps: steps}
	var facts []string
	for _, need := range plan.needs {
		result, ok := run.resultOf(need.tool)
		if !ok {
			return run.reach(need)
		}
		facts = append(facts, summarize(result))
	}
	if plan.answer != "" {
		return testkit.Text(plan.answer)
	}
	return testkit.Text("Done: " + strings.Join(facts, "; ") + ".")
}

// toolSearchRun is what the Model reads from one request.
type toolSearchRun struct {
	request models.ModelRequest
	// steps are what the Run has done so far.
	steps []step
}

// reach returns the next step toward a need the Run has not met: call the
// Tool by its name when the request declares it, run it with call when the
// Model has its definition, or pick it the way the need says.
func (r toolSearchRun) reach(need toolSearchNeed) testkit.Script {
	arguments := json.RawMessage(need.args)
	if r.declared(need.tool) || need.reach == reachDirect {
		return testkit.Call(nextCall(r.request), need.tool, arguments)
	}
	if r.defined(need.tool) {
		return testkit.Call(nextCall(r.request), models.CallToolName, struct {
			Name       string          `json:"name"`
			Parameters json.RawMessage `json:"parameters"`
		}{need.tool, arguments})
	}
	set, _, _ := strings.Cut(need.tool, ".")
	switch {
	case need.reach == reachQuery && !r.picked(need.query):
		return r.pick(need.query)
	case need.reach == reachGroup && !r.picked(set):
		return r.pick(set)
	}
	return r.pick(need.tool)
}

// declared reports whether the request lists tool among its Tools.
func (r toolSearchRun) declared(tool string) bool {
	return slices.ContainsFunc(r.request.Tools, func(spec models.ToolSpec) bool { return spec.ID == tool })
}

// defined reports whether a Tool Result of the request holds the definition of
// tool, as pick returns it.
func (r toolSearchRun) defined(tool string) bool {
	return slices.ContainsFunc(r.request.Messages, func(message models.Message) bool {
		return message.ToolResult != nil && strings.Contains(testkit.MessageText(message), `{"name":"`+tool+`",`)
	})
}

// resultOf returns the result of a call of tool that succeeded in the Run.
func (r toolSearchRun) resultOf(tool string) (string, bool) {
	for _, taken := range r.steps {
		if taken.call.ToolID == tool && taken.succeeded() {
			return taken.text, true
		}
	}
	return "", false
}

// pickQuery are the arguments of pick.
type pickQuery struct {
	Query string `json:"query"`
}

// picked reports whether the Run picked query.
func (r toolSearchRun) picked(query string) bool {
	return slices.ContainsFunc(r.steps, func(taken step) bool {
		return taken.call.ToolID == models.PickToolName && decoded[pickQuery](string(taken.call.Arguments)).Query == query
	})
}

// pick returns the Script that picks query.
func (r toolSearchRun) pick(query string) testkit.Script {
	return testkit.Call(nextCall(r.request), models.PickToolName, pickQuery{query})
}

// summarize turns a JSON result of string fields into "key=value" pairs in key
// order.
func summarize(result string) string {
	fields := decoded[map[string]string](result)
	pairs := make([]string, 0, len(fields))
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		pairs = append(pairs, key+"="+fields[key])
	}
	return strings.Join(pairs, " ")
}
