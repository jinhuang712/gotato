package record

import (
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// startedCall scopes a ToolStarted event to the post-checkpoint index of the
// assistant Message that issued the call, so synthetic CallIDs reused across
// turns cannot alter an earlier Message's repair status.
type startedCall struct {
	msgIdx int
	call   models.ToolCallID
}

func lastToolCallIndex(messages []models.Message) int {
	for i, message := range slices.Backward(messages) {
		if message.Role == models.RoleAssistant && len(message.ToolCalls) > 0 {
			return i
		}
	}
	return -1
}

// Results that repair adds for Tool calls left without one.
const (
	// StoppedToolResult answers a call that started and never finished.
	StoppedToolResult = "The instance running this tool stopped before the tool finished. Whether the tool took effect is unknown."
	// notRunToolResult answers a call that never started.
	notRunToolResult = "This tool call was not run: the instance stopped before it started."
)

// repair answers, in memory, every Tool call that has no result. A Run whose
// writer stopped leaves such calls behind, and a provider refuses a request
// with an unanswered call. A call that started is reported as stopped with an
// unknown outcome, and one that never started as not run. Nothing is written
// for them: every load works them out the same way, with the same IDs.
func repair(messages []models.Message, started map[startedCall]bool, prefixLen int) []models.Message {
	var out []models.Message
	for i := 0; i < len(messages); {
		message := messages[i]
		if message.Role != models.RoleAssistant || len(message.ToolCalls) == 0 {
			if out != nil {
				out = append(out, message)
			}
			i++
			continue
		}
		out, i = repairCalls(out, messages, i, started, prefixLen)
	}
	if out == nil {
		return messages
	}
	return out
}

// repairCalls answers the calls of messages[i] that have no result: it appends
// messages[i], the Tool Results right after it and a result for each missing
// call to out, and returns out and the position to go on from. out stays nil
// while nothing needed an answer.
func repairCalls(out, messages []models.Message, i int, started map[startedCall]bool, prefixLen int) ([]models.Message, int) {
	missing, end := missingResults(messages, i)
	if len(missing) == 0 && out == nil {
		return nil, i + 1
	}
	if out == nil {
		out = append(make([]models.Message, 0, len(messages)+len(missing)), messages[:i]...)
	}
	out = append(out, messages[i:end]...)
	for _, call := range missing {
		if started[startedCall{msgIdx: i - prefixLen, call: call.ID}] {
			out = append(out, stoppedResult(call))
		} else {
			out = append(out, notRunResult(call))
		}
	}
	return out, end
}

// missingResults returns the calls of messages[i] that the Tool Results right
// after it do not answer, and the position past those results.
func missingResults(messages []models.Message, i int) (missing []models.ToolCall, end int) {
	answered := map[models.ToolCallID]bool{}
	end = i + 1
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

// stoppedResult is the failed result repair adds for a call that had started.
// Its ID comes from the call's, so every load works out the same Message.
func stoppedResult(call models.ToolCall) models.Message {
	return repairResultWith(call, true, StoppedToolResult)
}

// notRunResult is the failed result repair adds for a call that had not
// started, with an ID that comes from the call's, as stoppedResult's does.
func notRunResult(call models.ToolCall) models.Message {
	return repairResultWith(call, false, notRunToolResult)
}

// repairResultWith is the failed result repair adds for a call, with the
// text given; started says whether the call had started.
func repairResultWith(call models.ToolCall, started bool, text string) models.Message {
	return models.Message{
		ID:    models.MessageID("repair-" + string(call.ID)),
		Role:  models.RoleToolResult,
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		ToolResult: &models.ToolResult{
			CallID: call.ID, Status: models.ToolResultStatusFailed, Executed: started, SafeError: text,
		},
	}
}
