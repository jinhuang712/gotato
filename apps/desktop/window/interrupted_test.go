package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// crashedEvents are the Events of a Session whose Daemon was killed while
// bash ran, as the next Daemon serves them: the call has the result that says
// nobody knows what it did, and the Run ended as interrupted.
func crashedEvents(t *testing.T) []core.Event {
	t.Helper()
	head := func(n uint64) core.Header {
		h := core.NewHeader("s1", "run-1", 1)
		h.Number = n
		return h
	}
	bash := call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "sleep 60"})
	lost := models.ToolResult{CallID: "c1", Status: models.ToolResultStatusFailed, Code: contract.CauseInterrupted, Executed: true}
	return []core.Event{
		core.RunStarted{Header: head(1)},
		core.MessageCommitted{Header: head(2), Message: models.UserMessage("wait a minute"), Source: "prompt"},
		core.ReplyEnded{Header: head(3), Message: models.Message{ID: "m1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{bash}}},
		core.ToolStarted{Header: head(4), MessageID: "m1", CallID: "c1", ToolID: contract.ToolBash},
		core.ToolResultCommitted{Header: head(5), CallID: "c1", Status: lost.Status, Message: models.Message{ID: "t1", Role: models.RoleToolResult, ToolResult: &lost}},
		core.RunEnded{Header: head(6), Status: core.RunStatusFailed, Cause: contract.CauseInterrupted},
	}
}

// A conversation whose Daemon was killed during a tool call shows the call
// as interrupted, in the look of a failed call, and the Run as ended: no
// live work, and the composer starts a new Run.
func TestAnInterruptedCallShowsAsInterrupted(t *testing.T) {
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	for _, e := range crashedEvents(t) {
		r.feed(e)
	}
	cv := r.app.convs.byID["s1"]
	r.until("the work folds", func() bool { return r.shows("Worked") })
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	r.until("the interrupted call shows", func() bool { return slices.Contains(r.tt.Texts(), "interrupted") })
	if cv.live.Peek().Run().Running || cv.live.Peek().Run().Activity != timeline.ActivityIdle {
		t.Fatalf("the Run still shows as running: %+v", cv.live.Peek().Run())
	}
	tool := cv.live.Peek().Items()[len(cv.live.Peek().Items())-2].Tool
	if tool == nil || tool.State != timeline.ToolFailed {
		t.Fatalf("the call's line is %+v, want a failed call", tool)
	}
	for _, want := range []string{"sleep 60", "Interrupted."} {
		if !r.shows(want) {
			t.Errorf("the window does not show %q: %q", want, r.tt.Texts())
		}
	}
	r.app.draft.focus()
	r.say("what happened?", 0)
	r.until("the message starts a Run", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1
	})
	if n := r.daemon.count(func() int { return len(r.daemon.messages) }); n != 0 {
		t.Errorf("the message was queued into a Run that ended: %d", n)
	}
}

// A Run a provider refused shows what the provider answered under its
// cause, so the person reads the reason where the Run failed.
func TestAFailedRunShowsWhatTheProviderAnswered(t *testing.T) {
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	head := func(n uint64) core.Header {
		h := core.NewHeader("s1", "run-1", 1)
		h.Number = n
		return h
	}
	const answer = "model: HTTP 400: too many images"
	for _, e := range []core.Event{
		core.RunStarted{Header: head(1)},
		core.MessageCommitted{Header: head(2), Message: models.UserMessage("read these"), Source: "prompt"},
		core.RunEnded{Header: head(3), Status: core.RunStatusFailed, Cause: models.CodeModelFailure, Error: answer},
	} {
		r.feed(e)
	}
	r.until("the failed Run shows", func() bool { return r.shows("The model could not answer.") })
	if !r.shows(answer) {
		t.Errorf("the window does not show the provider's answer %q: %q", answer, r.tt.Texts())
	}
}
