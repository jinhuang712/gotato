package window

import (
	"fmt"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// worksOn has the Agent report one step, which is under way.
func (k *talk) worksOn(label string) {
	k.updates(contract.SessionUpdate{Title: "A task", Steps: []contract.Step{{Label: label, State: contract.StepInProgress}}})
}

// reports has the Agent report n steps, with done of them done and the next
// one under way.
func (k *talk) reports(n, done int) {
	update := contract.SessionUpdate{Title: "A task"}
	for i := range n {
		state := contract.StepPending
		switch {
		case i < done:
			state = contract.StepDone
		case i == done:
			state = contract.StepInProgress
		}
		update.Steps = append(update.Steps, contract.Step{Label: fmt.Sprint("Step ", i+1), State: state})
	}
	k.updates(update)
}

// updates has the Agent make one call of update_session.
func (k *talk) updates(update contract.SessionUpdate) {
	k.calls++
	id := models.ToolCallID(fmt.Sprint("call-", k.calls))
	c := call(k.t, string(id), contract.ToolUpdateSession, update)
	k.feed(core.ReplyEnded{Header: k.head(), Message: models.Message{ID: models.MessageID("r-" + id), Role: models.RoleAssistant, ToolCalls: []models.ToolCall{c}}})
	k.feed(core.ToolStarted{Header: k.head(), CallID: id})
	result := models.ToolResult{CallID: id, Status: models.ToolResultStatusOK}
	k.feed(core.ToolResultCommitted{Header: k.head(), CallID: id, Status: result.Status, Message: models.Message{Role: models.RoleToolResult, ToolResult: &result}})
	k.rest()
}

// A long list of steps takes no more room than a short one, and the step
// under way stands in its middle as the Agent goes on.
func TestALongProgressScrolls(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	height := func() float32 { return k.app.convs.byID["s1"].view.list.LayoutBounds().H }
	k.reports(3, 0)
	short := height()
	k.reports(stepsShown, 0)
	full := height()
	if short-full != 3*stepRow {
		t.Errorf("%d steps take %v more than 3, want %v", stepsShown, short-full, 3*stepRow)
	}
	first := place(t, k.tt, "Step 1")
	k.reports(20, 0)
	if height() != full || place(t, k.tt, "Step 1") != first {
		t.Errorf("20 steps leave the conversation %v and not %v", height(), full)
	}
	middle := first + (stepsShown-1)*stepRow/2
	for _, done := range []int{9, 10, 5} {
		k.reports(20, done)
		if y := place(t, k.tt, fmt.Sprint("Step ", done+1)); y != middle {
			t.Errorf("with %d done the next step is at %v, want %v", done, y, middle)
		}
	}
	k.reports(20, 20)
	if y := place(t, k.tt, "Step 20"); y != first+(stepsShown-1)*stepRow {
		t.Errorf("once all is done the last step is at %v", y)
	}
}
