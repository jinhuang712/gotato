package reftasks

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// playing is the fake Model of a task: play reads the whole request and gives
// the next reply.
func playing(play func(models.ModelRequest) testkit.Script) models.Model {
	return testkit.ModelFunc(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		return play(request), nil
	})
}

// step is a Tool call that a Run has made, with its result.
type step struct {
	call   models.ToolCall
	result models.ToolResult
	// text is the text of the result.
	text string
}

func (s step) succeeded() bool { return s.result.Status == models.ToolResultStatusOK }

// lastRun returns the last prompt of a request and the steps that its Run has
// taken since, in order.
func lastRun(messages []models.Message) (prompt string, steps []step) {
	for i, message := range slices.Backward(messages) {
		if message.Role == models.RoleUser {
			prompt, messages = testkit.PromptText(message), messages[i+1:]
			break
		}
	}
	calls := map[models.ToolCallID]models.ToolCall{}
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			calls[call.ID] = call
		}
		if result := message.ToolResult; result != nil {
			steps = append(steps, step{call: calls[result.CallID], result: *result, text: testkit.MessageText(message)})
		}
	}
	return prompt, steps
}

// nextCall is the number of the next Tool call: the Messages before it, so no
// other call of the Session has it.
func nextCall(request models.ModelRequest) int { return len(request.Messages) + 1 }

// decoded reads the result of a task's own Tool. It panics on another shape,
// since the fake and the Tool are both ours.
func decoded[T any](text string) T {
	var value T
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		panic("reftasks: a Tool's own result: " + err.Error())
	}
	return value
}

func containsWord(text, word string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`).MatchString(text)
}

// Shape is Messages without what differs between two plays of one task: their
// IDs, their usage and their model.
func Shape(messages []models.Message) string {
	var b strings.Builder
	for _, m := range messages {
		fmt.Fprintf(&b, "%s|%s|%s|%s", m.Role, m.StopReason, models.TextOf(m), models.ReasoningOf(m))
		for _, call := range m.ToolCalls {
			fmt.Fprintf(&b, "|call %s %s %s", call.ID, call.ToolID, call.Arguments)
		}
		if r := m.ToolResult; r != nil {
			fmt.Fprintf(&b, "|result %s %s %t %s", r.CallID, r.Status, r.Executed, r.SafeError)
		}
		b.WriteString("\n")
	}
	return b.String()
}
