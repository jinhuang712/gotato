package reftasks

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// ToolSearchName is the name of the tool_search task in reports. The task is
// for a stable prefix and a repeatable request on a Session with Tools its
// requests do not declare: the Agent offers one base Tool and three ToolSets, a
// dozen catalog Tools in all. The Model finds them with pick and runs them with
// call.
const ToolSearchName = "tool_search"

// toolSearchInstruction is the instruction of the tool_search task.
const toolSearchInstruction = "You answer questions about orders, shipping and stock. Use orders.lookup to find an order's status. " +
	"Other tools are behind pick and call: find the ones you need with pick, then run them with call. Answer in one short sentence."

// toolSearchSet is a ToolSet of fixed Tools. It keeps no state.
type toolSearchSet struct {
	name, description string
	mode              profile.ToolSetMode
	tools             []toolSearchTool
}

// toolSearchTool is one catalog Tool of the task. It returns its arguments,
// which are strings, with a fact of its own, so a result is the same on every
// play.
type toolSearchTool struct {
	set, id, description string
	effect               models.ToolEffect
	args                 []string
	// field and fact are what the Tool found: a field of its result, and its
	// value, in which "{order}" stands for the argument of that name.
	field, fact string
}

var toolSearchSets = []toolSearchSet{
	{
		name: "shop", description: "Orders of the shop: invoices, cancellations and addresses.", mode: profile.ToolSetListed,
		tools: []toolSearchTool{
			{
				id: "invoice", description: "Issues the invoice of an order and returns its number.",
				effect: models.ToolEffectRead, args: []string{"order"}, field: "number", fact: "INV-{order}",
			},
			{id: "cancel", description: "Cancels an order that has not shipped yet.", effect: models.ToolEffectWriteExternal, args: []string{"order"}},
			{id: "history", description: "Lists the past orders of a customer by the customer ID.", effect: models.ToolEffectRead, args: []string{"customer"}},
			{
				id: "address", description: "Changes the delivery address of an order before it ships.",
				effect: models.ToolEffectWriteExternal, args: []string{"order", "address"}, field: "confirmation", fact: "ADDR-{order}-73",
			},
		},
	},
	{
		name: "carrier", description: "The parcel carrier: prices, tracking and labels.", mode: profile.ToolSetListed,
		tools: []toolSearchTool{
			{
				id: "quote", description: "Quotes the price and transit time of shipping a parcel to a city.",
				effect: models.ToolEffectRead, args: []string{"city", "kg"}, field: "price", fact: "EUR 14.75",
			},
			{
				id: "track", description: "Follows a parcel by its tracking number and returns its last scan.",
				effect: models.ToolEffectRead, args: []string{"tracking"}, field: "last_scan", fact: "Grenoble",
			},
			{id: "label", description: "Prints the label to stick on the box of an order.", effect: models.ToolEffectWriteLocal, args: []string{"order"}},
		},
	},
	{
		name: "warehouse", description: "The tea warehouse: stock, reservations and shelves.", mode: profile.ToolSetFolded,
		tools: []toolSearchTool{
			{id: "stock", description: "Counts the units of an item on the shelves.", effect: models.ToolEffectRead, args: []string{"sku"}, field: "available", fact: "12"},
			{
				id: "reserve", description: "Holds units of an item for an order so nobody else can buy them.",
				effect: models.ToolEffectWriteLocal, args: []string{"order", "sku", "units"}, field: "reservation", fact: "H-{order}-{sku}-{units}",
			},
			{id: "restock", description: "Orders more units of an item from its supplier.", effect: models.ToolEffectWriteExternal, args: []string{"sku", "units"}},
			{id: "locations", description: "Lists the shelves where an item is stored.", effect: models.ToolEffectRead, args: []string{"sku"}},
			{id: "audit", description: "Starts a count of one shelf and reports the differences.", effect: models.ToolEffectRead, args: []string{"shelf"}},
		},
	},
}

// Spec implements core.ToolSet.
func (s toolSearchSet) Spec() models.ToolSetSpec {
	return models.ToolSetSpec{Name: s.name, Description: s.description}
}

// Tools implements core.ToolSet.
func (s toolSearchSet) Tools(context.Context) ([]models.Tool, error) {
	tools := make([]models.Tool, len(s.tools))
	for i, tool := range s.tools {
		tool.set = s.name
		tools[i] = tool
	}
	return tools, nil
}

// Spec implements models.Tool.
func (t toolSearchTool) Spec() models.ToolSpec {
	properties := map[string]any{}
	for _, arg := range t.args {
		properties[arg] = map[string]any{"type": "string"}
	}
	schema, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": t.args, "properties": properties,
	})
	return models.ToolSpec{ID: t.id, Description: t.description, InputSchema: schema, Effect: t.effect}
}

// Execute implements models.Tool.
func (t toolSearchTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var in map[string]string
	if err := json.Unmarshal(use.Arguments, &in); err != nil {
		return models.ToolResult{}, err
	}
	out := map[string]string{"result": t.set + "." + t.id + " done"}
	maps.Copy(out, in)
	if t.field != "" {
		fact := t.fact
		for name, value := range in {
			fact = strings.ReplaceAll(fact, "{"+name+"}", value)
		}
		out[t.field] = fact
	}
	encoded, _ := json.Marshal(out)
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindJSON, Text: string(encoded)}}}, nil
}

// ToolSearchToolSets returns the ToolSets the tool_search task adds to its
// Agent: the shop and the carrier as listed ToolSets, the warehouse as a folded
// one.
func ToolSearchToolSets() []profile.ToolSet {
	sets := make([]profile.ToolSet, len(toolSearchSets))
	for i, set := range toolSearchSets {
		sets[i] = profile.ToolSet{Set: set, Mode: set.mode}
	}
	return sets
}

// toolReach is how the Model reaches a Tool.
type toolReach string

const (
	reachBase   toolReach = "base"   // in the request's Tool list
	reachName   toolReach = "name"   // pick its name, then call
	reachQuery  toolReach = "query"  // pick a query, then call
	reachGroup  toolReach = "group"  // pick the folded ToolSet's name, pick its name, then call
	reachDirect toolReach = "direct" // call it by its own name, though the request does not declare it
)

// toolSearchNeed is a Tool that an answer needs, its arguments, how the Model
// reaches it and the query it picks for reachQuery.
type toolSearchNeed struct {
	tool, args string
	reach      toolReach
	query      string
}

// toolSearchPlan is one prompt of the task, the Tools it needs and the word its
// answer must hold. A plan that needs no Tool has its answer.
type toolSearchPlan struct {
	prompt string
	needs  []toolSearchNeed
	answer string
	want   string
}

// toolSearchPlans are the prompts of the task, in order.
var toolSearchPlans = []toolSearchPlan{
	{
		prompt: "What is the status and invoice number of order 8?", want: "INV-8",
		needs: []toolSearchNeed{
			{tool: ordersLookupID, args: `{"id":"8"}`, reach: reachBase},
			{tool: "shop.invoice", args: `{"order":"8"}`, reach: reachName},
		},
	},
	{
		prompt: "What would shipping a 1 kg parcel to Lyon cost?", want: "14.75",
		needs: []toolSearchNeed{{tool: "carrier.quote", args: `{"city":"Lyon","kg":"1"}`, reach: reachQuery, query: "shipping parcel"}},
	},
	{
		prompt: "What does the warehouse offer, and how many units of TEA-1 are in stock? Give the count in digits.", want: "12",
		needs: []toolSearchNeed{{tool: "warehouse.stock", args: `{"sku":"TEA-1"}`, reach: reachGroup}},
	},
	{
		prompt: "Hold 2 units of TEA-1 for order 8 and give me the reservation code.", want: "H-8-TEA-1-2",
		needs: []toolSearchNeed{{tool: "warehouse.reserve", args: `{"order":"8","sku":"TEA-1","units":"2"}`, reach: reachDirect}},
	},
	{
		prompt: "Change the address of order 8 to 5 Rue Lenoir and give me the confirmation code.", want: "ADDR-8-73",
		needs: []toolSearchNeed{{tool: "shop.address", args: `{"order":"8","address":"5 Rue Lenoir"}`, reach: reachName}},
	},
	{
		prompt: "In which city was my other parcel TRK-9 last scanned?", want: "Grenoble",
		needs: []toolSearchNeed{{tool: "carrier.track", args: `{"tracking":"TRK-9"}`, reach: reachName}},
	},
	{
		prompt: "Remind me of the invoice number from my first question.", want: "INV-8",
		answer: "The invoice number is INV-8.",
	},
}

// ToolSearchTask is the tool_search task: seven prompts on one Session, in
// which the Model finds Tools by name, by a query, and by the name of a folded
// ToolSet, runs them with call, calls a Tool the request does not declare by
// its own name, and uses a definition it read in an earlier Run. A Session
// that compacts between two Runs closes some of those definitions, and the
// Model picks them again when it needs them: it reads from the request which
// Tools and definitions it has.
func ToolSearchTask() Task {
	prompts, wants := make([]string, len(toolSearchPlans)), make([]string, len(toolSearchPlans))
	for i, plan := range toolSearchPlans {
		prompts[i], wants[i] = plan.prompt, plan.want
	}
	factsHold := answersHold(words, wants...)
	return Task{
		Name:        ToolSearchName,
		Instruction: toolSearchInstruction,
		Prompts:     prompts,
		Tools:       []models.Tool{OrdersLookup()},
		ToolSets:    ToolSearchToolSets(),
		Model:       playing(playToolSearch),
		Check: func(answers []string) error {
			if err := factsHold(answers); err != nil {
				return err
			}
			// The invoice alone says nothing about whether the order has shipped.
			for _, status := range []string{"processing", "being processed", "in process"} {
				if containsWord(strings.ToLower(answers[0]), status) {
					return nil
				}
			}
			return fmt.Errorf("answer 1 = %q, want the order to be processing", answers[0])
		},
	}
}
