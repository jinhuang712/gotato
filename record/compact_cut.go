package record

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// lastTurnStart returns the index where the latest Turn of run begins: the
// Run's last reply, so the next model call sees everything committed after it,
// or the Run's first Message when it has no reply yet. With no Messages of run
// it is the last Message that is not a tool result, so a tool call keeps its
// results.
func lastTurnStart(messages []models.Message, run models.RunID) int {
	if run != "" {
		if start := runTurnStart(messages, run); start >= 0 {
			return start
		}
	}
	i := len(messages) - 1
	for i > 0 && messages[i].Role == models.RoleToolResult {
		i--
	}
	return max(i, 0)
}

// runTurnStart returns the index of run's last reply, or of its first Message
// when it has no reply yet, or -1 when no Message is of run.
func runTurnStart(messages []models.Message, run models.RunID) int {
	first := -1
	for i, message := range slices.Backward(messages) {
		if message.RunID != run {
			continue
		}
		if message.Role == models.RoleAssistant {
			return i
		}
		first = i
	}
	return first
}

// withinBudget returns the lowest index, not below floor, from which the
// Messages fit in budget tokens. It is len(messages) when even the last does
// not fit.
func withinBudget(messages []models.Message, budget, floor int) int {
	total := 0
	start := len(messages)
	for i := len(messages) - 1; i >= floor; i-- {
		total += estimateTokens(messages[i : i+1])
		if total > budget {
			break
		}
		start = i
	}
	return start
}

// runStart returns the index of the first Message of the latest Run, not
// counting the Run skip, the one that is starting. Without Run IDs it is the
// last user Message.
func runStart(messages []models.Message, skip models.RunID) int {
	latest := latestRun(messages, skip)
	if latest == "" {
		return lastUserMessage(messages)
	}
	// Messages with no Run after the Run's last stay in the tail; one before
	// its first is not part of it.
	start := len(messages)
	for i, message := range slices.Backward(messages) {
		if message.RunID == latest {
			start = i
		} else if start < len(messages) {
			break
		}
	}
	return start
}

// latestRun returns the Run of the last Message that has one other than skip,
// or "" when none has.
func latestRun(messages []models.Message, skip models.RunID) models.RunID {
	for _, message := range slices.Backward(messages) {
		if id := message.RunID; id != "" && id != skip {
			return id
		}
	}
	return ""
}

// lastUserMessage returns the index of the last user Message, or 0 when there
// is none.
func lastUserMessage(messages []models.Message) int {
	for i, message := range slices.Backward(messages) {
		if message.Role == models.RoleUser {
			return i
		}
	}
	return 0
}

// turnCut returns the first index >= want that starts a Turn: a Message that
// is not a tool result, so a tool call keeps its result. It is 0 when want is
// 0 or less, and len(messages) when no Turn starts at or after want.
func turnCut(messages []models.Message, want int) int {
	if want <= 0 {
		return 0
	}
	for i := want; i < len(messages); i++ {
		if messages[i].Role != models.RoleToolResult {
			return i
		}
	}
	return len(messages)
}

// stretchStart returns when the earliest of the Messages was committed, or the
// zero time when no position says.
func stretchStart(messages []models.Message, position func(models.MessageID) (gotato.MessagePosition, bool)) time.Time {
	var from time.Time
	for _, message := range messages {
		if p, ok := position(message.ID); ok && !p.Time.IsZero() && (from.IsZero() || p.Time.Before(from)) {
			from = p.Time.UTC()
		}
	}
	return from
}
