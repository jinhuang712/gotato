package reftasks

import (
	"strconv"

	"github.com/jinhuang712/gotato/models"
)

// historyRun is the Messages of a finished Run of a prepared history: the
// question, one Tool call, its result and the answer.
func historyRun(question string, call models.ToolCall, content models.ContentPart, answer string) []models.Message {
	return []models.Message{
		models.UserMessage(question),
		{Role: models.RoleAssistant, StopReason: models.StopReasonToolCalls, ToolCalls: []models.ToolCall{call}},
		{Role: models.RoleToolResult, Parts: []models.ContentPart{content}, ToolResult: &models.ToolResult{
			CallID: call.ID, Status: models.ToolResultStatusOK, Executed: true,
		}},
		historyAnswer(answer),
	}
}

// historyAnswer is a reply that ends a Run of a prepared history.
func historyAnswer(text string) models.Message {
	answer := models.AssistantMessage(text)
	answer.StopReason = models.StopReasonEndTurn
	return answer
}

// numbered gives each Message of a prepared history its ID.
func numbered(messages []models.Message) []models.Message {
	for i := range messages {
		messages[i].ID = models.MessageID("history-" + strconv.Itoa(i+1))
	}
	return messages
}
