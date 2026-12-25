package compaction_test

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// The latest Turn starts at the Run's last reply, whatever follows it: tool
// results, a notice, a steer, or the user Message of an interrupt. On the
// Run's first Turn it starts at the Run's first Message, the prompt. With no
// Run to go by, it is the last Message that is not a tool result.
func TestLastTurnStartIsTheRunsLastReply(t *testing.T) {
	t.Parallel()
	user := func(run models.RunID) models.Message {
		m := models.UserMessage("u")
		m.RunID = run
		return m
	}
	reply := func(run models.RunID, calls int) models.Message {
		m := models.AssistantMessage("a")
		m.RunID = run
		for range calls {
			m.ToolCalls = append(m.ToolCalls, models.ToolCall{ID: "c", ToolID: "t"})
		}
		return m
	}
	result := func(run models.RunID) models.Message { return models.Message{RunID: run, Role: models.RoleToolResult} }
	notice := func(run models.RunID) models.Message { return models.Message{RunID: run, Role: models.RoleNotice} }
	cutOff := func(run models.RunID) models.Message {
		m := reply(run, 0)
		m.StopReason = models.StopReasonCutOff
		return m
	}
	for _, c := range []struct {
		name     string
		run      models.RunID
		messages []models.Message
		want     int
	}{
		{"tool results and a notice", "r1", []models.Message{user("r1"), reply("r1", 2), result("r1"), result("r1"), notice("r1")}, 1},
		{"a tool result, a steer and a notice", "r1", []models.Message{user("r1"), reply("r1", 1), result("r1"), user("r1"), notice("r1")}, 1},
		{"an interrupt keeps the cut-off reply", "r1", []models.Message{user("r0"), reply("r0", 0), user("r1"), cutOff("r1"), user("r1")}, 3},
		{"the first Turn keeps the prompt and its notice", "r1", []models.Message{user("r0"), reply("r0", 0), user("r1"), notice("r1")}, 2},
		{"no Run falls back to the last Message that is not a tool result", "", []models.Message{user(""), reply("", 1), result(""), result("")}, 1},
		{"no Run, and a notice last", "", []models.Message{user(""), reply("", 1), result(""), notice("")}, 3},
	} {
		if got := compaction.LastTurnStart(c.messages, c.run); got != c.want {
			t.Errorf("%s: lastTurnStart = %d, want %d", c.name, got, c.want)
		}
	}
}
