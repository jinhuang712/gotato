package record

import (
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// startedCall scopes a ToolStarted Event to the place of the assistant Message
// that made the call, among those read since the Checkpoint, so synthetic CallIDs reused across
// turns cannot alter an earlier Message's repair status.
type startedCall struct {
	reply int
	call  models.ToolCallID
}

func lastToolCallIndex(messages []models.Message) int {
	for i, message := range slices.Backward(messages) {
		if message.Role == models.RoleAssistant && len(message.ToolCalls) > 0 {
			return i
		}
	}
	return -1
}

// repair answers, in memory, every Tool call that has no result. A Run whose
// writer stopped leaves such calls behind, and a provider refuses a request
// with an unanswered call. A call that started is reported as stopped with an
// unknown outcome, and one that never started as not run. A load writes nothing
// for them. last are the answers at the end of whole: a writer can make those
// facts, since what it appends to the log comes right after their call.
func repair(messages []models.Message, started map[startedCall]bool) (whole, last []models.Message) {
	whole = make([]models.Message, 0, len(messages))
	for i := 0; i < len(messages); {
		missing, end := missingResults(messages, i)
		whole = append(whole, messages[i:end]...)
		last = nil
		for _, call := range missing {
			last = append(last, writerGone().answer(messages[i], call.ID, started[startedCall{reply: i, call: call.ID}]))
		}
		whole = append(whole, last...)
		i = end
	}
	return whole, last
}

// missingResults returns the calls of messages[i] that the Tool Results right
// after it do not answer, and the position past those results. A Message that
// calls no Tool misses none.
func missingResults(messages []models.Message, i int) (missing []models.ToolCall, end int) {
	answered := map[models.ToolCallID]bool{}
	end = i + 1
	if messages[i].Role != models.RoleAssistant || len(messages[i].ToolCalls) == 0 {
		return nil, end
	}
	for ; end < len(messages) && messages[end].Role == models.RoleToolResult; end++ {
		if result := messages[end].ToolResult; result != nil {
			answered[result.CallID] = true
		}
	}
	for _, call := range messages[i].ToolCalls {
		if !answered[call.ID] {
			missing = append(missing, call)
		}
	}
	return missing, end
}
