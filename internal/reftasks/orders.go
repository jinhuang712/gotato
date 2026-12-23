package reftasks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// workloadInstruction is the instruction every reference task uses.
const workloadInstruction = "You answer questions about orders. Use orders.lookup to find an order's status. " +
	"If a lookup fails, say so, or follow the user's fallback. Answer in one short sentence."

// ordersLookupID is the Tool every reference task offers.
const ordersLookupID = "orders.lookup"

// orders are the orders OrdersLookup knows. Order 7 does not exist.
var orders = map[string]string{"42": "shipped", "17": "delivered", "8": "processing"}

// OrdersLookup is the reference workload's Tool: it finds an order by its ID
// and fails for an order it does not know, so a task can recover from a tool
// error. Its Effect is read.
func OrdersLookup() models.Tool {
	return testkit.MustTool(ordersLookupID, "Finds an order by its ID and returns its status.", models.ToolEffectRead,
		func(_ context.Context, in struct {
			ID string `json:"id" description:"the order ID, such as 42"`
		}) (map[string]string, error) {
			status, ok := orders[in.ID]
			if !ok && historyOrder(in.ID) {
				status, ok = "delivered", true
			}
			if !ok {
				return nil, publicError(fmt.Sprintf("order %s not found", in.ID))
			}
			return map[string]string{"id": in.ID, "status": status}, nil
		})
}

// firstHistoryOrder is the number of the first order of OrderHistory. The
// orders that a prompt asks about have smaller ones.
const firstHistoryOrder = 1000

// historyOrder reports whether id is one of the orders a prepared history
// asks about.
func historyOrder(id string) bool {
	n, err := strconv.Atoi(id)
	return err == nil && n >= firstHistoryOrder
}

// LookupTask asks for one order: the model looks it up and answers.
func LookupTask() Task {
	return Task{
		Name:        "lookup",
		Instruction: workloadInstruction,
		Prompts:     []string{"Where is order 42?"},
		Tools:       []models.Tool{OrdersLookup()},
		Model:       playing(ordersModel{}.play),
		Check:       answersHold(phrase, "shipped"),
	}
}

// ConversationTask is ten prompts on one Session, with three lookups, and a
// last question the model can answer only from the history.
func ConversationTask() Task {
	prompts := []string{
		"Hi, I have a few questions about my orders.",
		"Where is order 42?",
		"Thanks. And order 17?",
		"Is that one already with me?",
		"Good. Please also check order 8.",
		"When do you think it will ship?",
		"I see. Can you keep that in mind?",
		"One more thing: how do I return an order?",
		"Thank you, that helps.",
		"Before I go: which order numbers did I ask about?",
	}
	wants := make([]string, len(prompts))
	wants[len(wants)-1] = "42 17 8"
	return Task{
		Name:        "conversation",
		Instruction: workloadInstruction,
		Prompts:     prompts,
		Tools:       []models.Tool{OrdersLookup()},
		Model:       playing(ordersModel{}.play),
		Check:       answersHold(words, wants...),
	}
}

// ToolErrorTask asks for an order that does not exist, with a fallback. The
// fake model also gets its first call wrong, so the task covers both kinds of
// failed tool call: arguments the schema check refuses, and a tool that
// fails. A play passes when the model recovers and answers from the fallback.
func ToolErrorTask() Task {
	return Task{
		Name:        "tool_error",
		Instruction: workloadInstruction,
		Prompts:     []string{"Look up order 7. If it does not exist, look up order 42 instead and tell me its status."},
		Tools:       []models.Tool{OrdersLookup()},
		Model:       playing(ordersModel{wrongFirstCall: true}.play),
		Check:       answersHold(phrase, "shipped"),
	}
}

// HistoryTask is a lookup in a Session that already holds size messages, for
// the cold-load and per-Turn measurements at that size. Its MaxMessages
// leaves the default room on top of the history, so a larger size never meets
// the default limit.
func HistoryTask(size int) Task {
	limits := core.DefaultLimits()
	limits.MaxMessages += uint32(size)
	return Task{
		Name:        "history_" + strconv.Itoa(size),
		Instruction: workloadInstruction,
		History:     OrderHistory(size),
		Prompts:     []string{"Where is order 42?"},
		Tools:       []models.Tool{OrdersLookup()},
		Model:       playing(ordersModel{}.play),
		Limits:      &limits,
		Check:       answersHold(phrase, "shipped"),
	}
}

// OrderHistory returns size committed Messages of earlier lookups: a
// question, the tool call, its result and the answer, repeated, ending with
// an answer. An odd size is rounded down.
func OrderHistory(size int) []models.Message {
	const lookup, exchange = 4, 2 // Messages of a Run with a Tool call, and of one without
	messages := make([]models.Message, 0, size)
	for n := firstHistoryOrder; len(messages)+exchange <= size; n++ {
		id := strconv.Itoa(n)
		question := "Where is order " + id + "? I ordered it a while ago and would like an update."
		if len(messages)+lookup > size {
			messages = append(messages, models.UserMessage(question),
				historyAnswer("I can look up order "+id+" for you as soon as you confirm the number."))
			continue
		}
		messages = append(messages, historyRun(question,
			models.ToolCall{ID: models.ToolCallID("history-call-" + id), ToolID: ordersLookupID, Arguments: []byte(`{"id":"` + id + `"}`)},
			models.ContentPart{Kind: models.ContentKindJSON, Text: `{"id":"` + id + `","status":"delivered"}`},
			"Order "+id+" was delivered. Let me know if anything is missing from the package.")...)
	}
	return numbered(messages)
}
