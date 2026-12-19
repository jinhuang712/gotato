package reftasks

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/runtime/profile"
)

// The tool_search task (GOALS.md O3 and O2 on a Session whose Tools load
// and unload): the Agent offers one base Tool and three ToolSets, a dozen
// catalog Tools in all. The Model finds them with search_tools.
const (
	// ToolSearchName is the task's name in reports.
	ToolSearchName = "tool_search"
	// ShopSetName and CarrierSetName are the task's listed ToolSets.
	ShopSetName    = "shop"
	CarrierSetName = "carrier"
	// WarehouseSetName is the task's folded ToolSet.
	WarehouseSetName = "warehouse"
)

// toolSearchInstruction is the instruction of the tool_search task.
const toolSearchInstruction = "You answer questions about orders, shipping and stock. Use orders.lookup to find an order's status. " +
	"Other tools are in the catalog of search_tools: load the ones you need, then call them. Answer in one short sentence."

// toolSearchTool is one catalog Tool of the task: its local ID, its
// description, its Effect and the string arguments it reads.
type toolSearchTool struct {
	id, description string
	effect          models.ToolEffect
	args            []string
}

var toolSearchTools = map[string][]toolSearchTool{
	ShopSetName: {
		{"invoice", "Issues the invoice of an order and returns its number.", models.ToolEffectRead, []string{"order"}},
		{"cancel", "Cancels an order that has not shipped yet.", models.ToolEffectWriteExternal, []string{"order"}},
		{"history", "Lists the past orders of a customer by the customer ID.", models.ToolEffectRead, []string{"customer"}},
		{"address", "Changes the delivery address of an order before it ships.", models.ToolEffectWriteExternal, []string{"order", "address"}},
	},
	CarrierSetName: {
		{"quote", "Quotes the price and transit time of shipping a parcel to a city.", models.ToolEffectRead, []string{"city", "kg"}},
		{"track", "Follows a parcel by its tracking number and returns its last scan.", models.ToolEffectRead, []string{"tracking"}},
		{"label", "Prints the label to stick on the box of an order.", models.ToolEffectWriteLocal, []string{"order"}},
	},
	WarehouseSetName: {
		{"stock", "Counts the units of an item on the shelves.", models.ToolEffectRead, []string{"sku"}},
		{"reserve", "Holds units of an item for an order so nobody else can buy them.", models.ToolEffectWriteLocal, []string{"order", "sku", "units"}},
		{"restock", "Orders more units of an item from its supplier.", models.ToolEffectWriteExternal, []string{"sku", "units"}},
		{"locations", "Lists the shelves where an item is stored.", models.ToolEffectRead, []string{"sku"}},
		{"audit", "Starts a count of one shelf and reports the differences.", models.ToolEffectRead, []string{"shelf"}},
	},
}

var toolSearchSetDescriptions = map[string]string{
	ShopSetName:      "Orders of the shop: invoices, cancellations and addresses.",
	CarrierSetName:   "The parcel carrier: prices, tracking and labels.",
	WarehouseSetName: "The tea warehouse: stock, reservations and shelves.",
}

// toolSearchSet is a ToolSet of fixed Tools. It keeps no state.
type toolSearchSet struct {
	name  string
	tools []models.Tool
}

func (s toolSearchSet) Spec() models.ToolSetSpec {
	return models.ToolSetSpec{Name: s.name, Description: toolSearchSetDescriptions[s.name]}
}

func (s toolSearchSet) Tools(context.Context) ([]models.Tool, error) { return s.tools, nil }

// newToolSearchSet builds one ToolSet of the task. Each Tool returns its
// string arguments with a fixed fact of its own, so a result is the same on
// every play.
func newToolSearchSet(name string) toolSearchSet {
	set := toolSearchSet{name: name}
	for _, def := range toolSearchTools[name] {
		props := map[string]any{}
		for _, arg := range def.args {
			props[arg] = map[string]any{"type": "string"}
		}
		schema, _ := json.Marshal(map[string]any{
			"type": "object", "additionalProperties": false, "required": def.args, "properties": props,
		})
		tool := toolSearchFunc{
			spec: models.ToolSpec{ID: def.id, Description: def.description, InputSchema: schema},
			fact: name + "." + def.id + " done",
		}
		set.tools = append(set.tools, models.ToolWithEffect(tool, def.effect))
	}
	return set
}

// toolSearchFunc is a Tool that echoes its arguments with a fixed fact.
type toolSearchFunc struct {
	spec models.ToolSpec
	fact string
}

func (t toolSearchFunc) Spec() models.ToolSpec { return t.spec }

func (t toolSearchFunc) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var in map[string]string
	if err := json.Unmarshal(use.Arguments, &in); err != nil {
		return models.ToolResult{}, err
	}
	out := map[string]string{"result": t.fact}
	maps.Copy(out, in)
	switch t.spec.ID {
	case "invoice":
		out["number"] = "INV-" + in["order"]
	case "quote":
		out["price"] = "EUR 14.75"
	case "stock":
		out["available"] = "12"
	case "reserve":
		out["reservation"] = "H-" + in["order"] + "-" + in["sku"] + "-" + in["units"]
	case "address":
		out["confirmation"] = "ADDR-" + in["order"] + "-73"
	case "track":
		out["last_scan"] = "Grenoble"
	}
	encoded, _ := json.Marshal(out)
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindJSON, Text: string(encoded)}}}, nil
}

// ToolSearchToolSets returns the ToolSets the tool_search task adds to its
// Agent: the shop and the carrier as listed ToolSets, the warehouse as a folded
// one.
func ToolSearchToolSets() []profile.ToolSet {
	return []profile.ToolSet{
		{Set: newToolSearchSet(ShopSetName), Mode: profile.ToolSetListed},
		{Set: newToolSearchSet(CarrierSetName), Mode: profile.ToolSetListed},
		{Set: newToolSearchSet(WarehouseSetName), Mode: profile.ToolSetFolded},
	}
}

// How the Model reaches a Tool it does not see yet.
const (
	reachBase     = "base"     // visible always
	reachName     = "name"     // search_tools by name
	reachQuery    = "query"    // search_tools by a query
	reachExpand   = "expand"   // list the folded ToolSet, then load by name
	reachCareless = "careless" // call it unloaded, read "loaded now", call again
)

type toolSearchNeed struct {
	tool, args, reach, query string
}

type toolSearchPlan struct {
	needs  []toolSearchNeed
	answer string
	// keyword is what the Run's answer must hold.
	keyword string
}

// The prompts of the task, in order.
var toolSearchPrompts = []string{
	"What is the status and invoice number of order 8?",
	"What would shipping a 1 kg parcel to Lyon cost?",
	"What does the warehouse offer, and how many units of TEA-1 are in stock? Give the count in digits.",
	"Hold 2 units of TEA-1 for order 8 and give me the reservation code.",
	"Change the address of order 8 to 5 Rue Lenoir and give me the confirmation code.",
	"In which city was my other parcel TRK-9 last scanned?",
	"Remind me of the invoice number from my first question.",
}

// toolSearchPlans is what the Model does for each prompt.
var toolSearchPlans = map[string]toolSearchPlan{
	toolSearchPrompts[0]: {keyword: "INV-8", needs: []toolSearchNeed{
		{tool: ordersLookupID, args: `{"id":"8"}`, reach: reachBase},
		{tool: "shop.invoice", args: `{"order":"8"}`, reach: reachName},
	}},
	toolSearchPrompts[1]: {keyword: "14.75", needs: []toolSearchNeed{
		{tool: "carrier.quote", args: `{"city":"Lyon","kg":"1"}`, reach: reachQuery, query: "shipping parcel"},
	}},
	toolSearchPrompts[2]: {keyword: "12", needs: []toolSearchNeed{
		{tool: "warehouse.stock", args: `{"sku":"TEA-1"}`, reach: reachExpand},
	}},
	toolSearchPrompts[3]: {keyword: "H-8-TEA-1-2", needs: []toolSearchNeed{
		{tool: "warehouse.reserve", args: `{"order":"8","sku":"TEA-1","units":"2"}`, reach: reachCareless},
	}},
	toolSearchPrompts[4]: {keyword: "ADDR-8-73", needs: []toolSearchNeed{
		{tool: "shop.address", args: `{"order":"8","address":"5 Rue Lenoir"}`, reach: reachName},
	}},
	toolSearchPrompts[5]: {keyword: "Grenoble", needs: []toolSearchNeed{
		{tool: "carrier.track", args: `{"tracking":"TRK-9"}`, reach: reachName},
	}},
	toolSearchPrompts[6]: {keyword: "INV-8", answer: "The invoice number is INV-8."},
}

// ToolSearchTask is the tool_search task: seven prompts on one Session, in
// which the Model loads Tools by name, by a query, and by listing a folded
// ToolSet, calls a Tool it did not load and calls it again once it is loaded,
// and uses a Tool it loaded in an earlier Run. A Session that compacts between
// two Runs unloads some of them, and the Model loads them again when it needs
// them: it reads from the request which Tools it has.
func ToolSearchTask() Task {
	return Task{
		Name:        ToolSearchName,
		Instruction: toolSearchInstruction,
		Prompts:     toolSearchPrompts,
		Tools:       []models.Tool{OrdersLookup()},
		ToolSets:    ToolSearchToolSets(),
		Model:       toolSearchModel{},
		Check: func(answers []string) error {
			if len(answers) != len(toolSearchPrompts) {
				return fmt.Errorf("got %d answers, want %d", len(answers), len(toolSearchPrompts))
			}
			// [CONTRACT] the invoice alone says nothing about whether the order has shipped.
			status := strings.ToLower(answers[0])
			if !containsWord(status, "processing") && !containsWord(status, "being processed") && !containsWord(status, "in process") {
				return fmt.Errorf("answer 1 = %q, want the order to be processing", answers[0])
			}
			for i, prompt := range toolSearchPrompts {
				answer := strings.ToLower(strings.ReplaceAll(answers[i], ",", "."))
				if want := toolSearchPlans[prompt].keyword; !containsWord(answer, strings.ToLower(want)) {
					return fmt.Errorf("answer %d = %q, want it to hold %q", i+1, answers[i], want)
				}
			}
			return nil
		},
	}
}

// toolSearchModel plays the task from the request alone: the Tools it sees
// say what is loaded, the Messages of the Run say what it has done.
type toolSearchModel struct{}

// Stream implements models.Model.
func (toolSearchModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	return playScript(playToolSearch(request)), nil
}

// Config states nothing: no window, no retention, no sampling.
func (toolSearchModel) Config() models.ModelConfig { return models.ModelConfig{} }

func playToolSearch(request models.ModelRequest) testkit.Script {
	prompt, results := lastPrompt(request.Messages)
	plan, ok := toolSearchPlans[prompt]
	if !ok {
		return testkit.Text("Noted.")
	}
	// The maps are made here, not in a helper that returns them, so that
	// they stay on the stack.
	messages := sinceLastPrompt(request.Messages)
	run := toolSearchRun{
		calls:   toolCallsByID(messages),
		results: map[models.ToolCallID]models.ToolResult{},
		visible: map[string]bool{},
		n:       len(request.Messages) + 1,
	}
	run.read(results, request.Tools)
	var facts []string
	for _, need := range plan.needs {
		if text, done := run.succeeded(need.tool); done {
			facts = append(facts, summarize(text))
			continue
		}
		return run.reach(need)
	}
	if plan.answer != "" {
		return testkit.Text(plan.answer)
	}
	return testkit.Text("Done: " + strings.Join(facts, "; ") + ".")
}

// toolSearchRun is what the Model reads from one request: the Run's calls
// and their results, the Tools it sees, and the number of its next call.
type toolSearchRun struct {
	calls   map[models.ToolCallID]models.ToolCall
	results map[models.ToolCallID]models.ToolResult
	visible map[string]bool
	n       int
}

// sinceLastPrompt returns what the Run has done so far: the calls after the
// last prompt, with the results they got.
func sinceLastPrompt(messages []models.Message) []models.Message {
	for i, v := range slices.Backward(messages) {
		if v.Role == models.RoleUser {
			return messages[i+1:]
		}
	}
	return nil
}

// read indexes the Run's results and the Tools visible in the request.
func (r toolSearchRun) read(results []models.ToolResult, tools []models.ToolSpec) {
	for _, result := range results {
		r.results[result.CallID] = result
	}
	for _, spec := range tools {
		r.visible[spec.ID] = true
	}
}

// reach returns the next step toward a need the Run has not met: call the
// Tool when it is visible, or search for it the way the need says.
func (r toolSearchRun) reach(need toolSearchNeed) testkit.Script {
	if r.visible[need.tool] {
		return r.call(need.tool, need.args)
	}
	set, _, _ := strings.Cut(need.tool, ".")
	switch {
	case need.reach == reachCareless && !r.tried(need.tool):
		return r.call(need.tool, need.args)
	case need.reach == reachQuery && !r.searched("queries", need.query):
		return r.search("queries", []string{need.query})
	case need.reach == reachExpand && !r.searched("toolset", set):
		return r.search("toolset", set)
	}
	return r.search("names", []string{need.tool})
}

// succeeded returns the text of a call of tool that succeeded in the Run.
func (r toolSearchRun) succeeded(tool string) (string, bool) {
	for id, call := range r.calls {
		if result, ok := r.results[id]; ok && call.ToolID == tool && result.Status == models.ToolResultStatusOK {
			return resultText(result), true
		}
	}
	return "", false
}

// searched reports whether the Run called search_tools with value in key.
func (r toolSearchRun) searched(key, value string) bool {
	for _, call := range r.calls {
		if call.ToolID != models.SearchToolName {
			continue
		}
		var in map[string]json.RawMessage
		if json.Unmarshal(call.Arguments, &in) == nil && strings.Contains(string(in[key]), value) {
			return true
		}
	}
	return false
}

// tried reports whether the Run called tool.
func (r toolSearchRun) tried(tool string) bool {
	for _, call := range r.calls {
		if call.ToolID == tool {
			return true
		}
	}
	return false
}

// call returns the Script that calls tool with arguments.
func (r toolSearchRun) call(tool, arguments string) testkit.Script {
	return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("call-" + strconv.Itoa(r.n)), ToolID: tool, Arguments: []byte(arguments)})
}

// search returns the Script that calls search_tools with key set to value.
func (r toolSearchRun) search(key string, value any) testkit.Script {
	encoded, _ := json.Marshal(map[string]any{key: value})
	return r.call(models.SearchToolName, string(encoded))
}

// summarize turns a JSON result of string fields into "key=value" pairs in key
// order.
func summarize(text string) string {
	var fields map[string]string
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		return text
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, key := range keys {
		pairs[i] = key + "=" + fields[key]
	}
	return strings.Join(pairs, " ")
}

// WithLoadedToolsOf is a record.Option for a Record made from messages alone:
// it sets as loaded the catalog Tools the Tool Results among them list, in
// order, which is what a Session that played them holds as long as it did not
// compact. A Record built with record.WithMessages starts with no loaded
// Tools, so a check that copies a Session's history to a new Record adds this.
func WithLoadedToolsOf(messages []models.Message) record.Option {
	var ids []string
	for _, message := range messages {
		if message.ToolResult == nil {
			continue
		}
		for _, id := range message.ToolResult.LoadedTools {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return func(r *record.Record) { r.SetLoadedTools(ids) }
}
