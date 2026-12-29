package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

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

// lostReadEvents are the Events of a Session whose Daemon was killed after a
// read ended, and its output was spilled, and before its result was stored.
func lostReadEvents(t *testing.T) []core.Event {
	t.Helper()
	var number uint64
	head := func() core.Header {
		number++
		h := core.NewHeader("s1", "run-1", 1)
		h.Number, h.Time = number, fixedNow
		return h
	}
	read := call(t, "c1", contract.ToolRead, map[string]string{"path": "chat.go", "tool_call_recap": "Read the chat view"})
	lost := models.ToolResult{CallID: "c1", Status: models.ToolResultStatusFailed, Code: contract.CauseInterrupted, Executed: true}
	return []core.Event{
		core.RunStarted{Header: head()},
		core.MessageCommitted{Header: head(), Message: models.UserMessage("read it"), Source: "prompt"},
		core.ReplyEnded{Header: head(), Message: models.Message{ID: "m1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{read}}},
		core.ToolStarted{Header: head(), MessageID: "m1", CallID: "c1", ToolID: contract.ToolRead},
		core.ToolProgress{Header: head(), CallID: "c1", Text: "partial output"},
		core.ToolEnded{Header: head(), CallID: "c1", ToolID: contract.ToolRead, Status: models.ToolResultStatusOK, Executed: true, ElapsedMS: 12_000},
		core.ToolResultSpilled{Header: head(), CallID: "c1", ToolID: contract.ToolRead, Bytes: 90_000},
		core.ToolResultCommitted{Header: head(), CallID: "c1", Status: lost.Status, Message: models.Message{ID: "t1", Role: models.RoleToolResult,
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: record.StoppedToolResult}}, ToolResult: &lost}},
		core.RunEnded{Header: head(), Status: core.RunStatusFailed, Cause: contract.CauseInterrupted},
	}
}

// A call that ended ok and lost its result says that the result is not there,
// at every detail level, and not that the call failed or was interrupted. The
// words that stand in for the result are not shown as the file it read.
func TestALostResultShowsAsUnavailable(t *testing.T) {
	for _, level := range []string{detailBrief, detailDefault, detailVerbose} {
		a, cv := conversationOf(lostReadEvents(t), nil)
		setDetail(a, level)
		tt := detailTester(t, a, ui.TesterOptions{})
		if level != detailVerbose {
			if err := tt.Click("Read the chat view"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
		texts := tt.Texts()
		for _, want := range []string{"result unavailable", "Result unavailable"} {
			if !slices.Contains(texts, want) {
				t.Errorf("%s: the window does not show %q: %q", level, want, texts)
			}
		}
		for _, wrong := range []string{"failed", "interrupted", "No output", "partial output", record.StoppedToolResult} {
			if slices.Contains(texts, wrong) {
				t.Errorf("%s: the window shows %q: %q", level, wrong, texts)
			}
		}
		tool := cv.live.Peek().Items()[1].Tool
		if failed(tool) || callUse(tool) != (mcpUse{calls: 1, ended: 1, took: 12 * time.Second}) {
			t.Errorf("%s: the call is %+v, want one that went well in 12 seconds", level, tool)
		}
	}
}
