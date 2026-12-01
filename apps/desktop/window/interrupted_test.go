package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// crashedEvents are the Events of a Session whose Daemon was killed while
// bash ran, as the next Daemon serves them: the Run ended as interrupted and
// the call answered with the interrupted result.
func crashedEvents(t *testing.T) []gotato.Event {
	t.Helper()
	head := func(n uint64) gotato.Header {
		h := gotato.NewHeader("s1", "run-1", 1)
		h.Number = n
		return h
	}
	bash := call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "sleep 60"})
	text := "The Daemon stopped while this call ran."
	result := &models.ToolResult{
		CallID: "c1", Status: models.ToolResultStatusFailed, Executed: true, SafeError: text,
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}, Metadata: map[string]string{contract.MetaInterrupted: "true"},
	}
	return []gotato.Event{
		gotato.RunStarted{Header: head(1)},
		gotato.MessageCommitted{Header: head(2), Message: models.UserMessage("wait a minute"), Source: "prompt"},
		gotato.ReplyEnded{Header: head(3), Message: models.Message{ID: "m1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{bash}}},
		gotato.ToolStarted{Header: head(4), MessageID: "m1", CallID: "c1", ToolID: contract.ToolBash},
		gotato.RunEnded{Header: head(5), Status: gotato.RunStatusFailed, Cause: "interrupted"},
		gotato.ToolResultCommitted{Header: head(6), CallID: "c1", Status: models.ToolResultStatusFailed,
			Message: models.Message{ID: "r1", Role: models.RoleToolResult, ToolResult: result}},
	}
}

// A conversation whose Daemon was killed during a tool call shows the call
// as interrupted, in the look of a failed call, and the Run as ended: no
// live work, and the composer starts a new Run.
func TestAnInterruptedCallShowsAsInterrupted(t *testing.T) {
	r := newRig(t)
	r.app.sessions = []contract.SessionInfo{{ID: "s1", Title: "A task"}}
	r.app.open("s1")
	for _, e := range crashedEvents(t) {
		r.feed(e)
	}
	cv := r.app.convs["s1"]
	r.until("the interrupted call shows", func() bool { return slices.Contains(r.tt.Texts(), "interrupted") })
	if cv.state.Run().Running || cv.state.Run().Activity != timeline.ActivityIdle {
		t.Fatalf("the Run still shows as running: %+v", cv.state.Run())
	}
	tool := cv.state.Items()[len(cv.state.Items())-2].Tool
	if tool == nil || tool.State != timeline.ToolFailed {
		t.Fatalf("the call's line is %+v, want a failed call", tool)
	}
	for _, want := range []string{"Ran", "sleep 60", "Failed: interrupted"} {
		if !r.shows(want) {
			t.Errorf("the window does not show %q: %q", want, r.tt.Texts())
		}
	}
	r.say("what happened?", 0)
	r.until("the message starts a Run", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1
	})
	if n := r.daemon.count(func() int { return len(r.daemon.messages) }); n != 0 {
		t.Errorf("the message was queued into a Run that ended: %d", n)
	}
}
