package timeline_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

func TestRequestOriginsFollowCommittedInputs(t *testing.T) {
	q := newSeq()
	head := func(turn models.TurnNumber) core.Header { return turnAt(turn, q.stored()) }
	prompt := wording.Said{Words: "Read @File #1.", Files: []contract.Attachment{
		{Label: "File #1", Path: "/private/attachment.txt", Note: "text"},
	}}
	report := call(t, "report", contract.ToolUpdateSession, map[string]string{"title": "Private title"})
	read := call(t, "read", contract.ToolRead, map[string]string{"path": "notes.txt", "tool_call_recap": "Inspect private notes"})
	bash := call(t, "bash", contract.ToolBash, map[string]string{"command": "echo private-command"})
	result := func(turn models.TurnNumber, c models.ToolCall) core.Event {
		return core.ToolResultCommitted{Header: head(turn), CallID: c.ID, Status: models.ToolResultStatusOK,
			Message: resultMsg(models.MessageID(c.ID), c.ID, models.ToolResultStatusOK, "Private result", nil)}
	}
	s := fold([]core.Event{
		core.RunStarted{Header: head(0)},
		core.MessageCommitted{Header: head(0), Message: messageOf("u1", prompt), Source: core.MessageSourcePrompt},
		core.TurnStarted{Header: head(1)},
		core.ReplyStarted{Header: head(1), MessageID: "attempt1"},
		core.ModelRetried{Header: head(1), Attempt: 1},
		core.ReplyStarted{Header: head(1), MessageID: "attempt2"},
		core.ReplyEnded{Header: head(1), Message: replyMsg("attempt2", "Private reply", "Private reasoning", report, read)},
		result(1, report),
		result(1, read),
		core.TurnEnded{Header: head(1)},
		core.TurnStarted{Header: head(2)},
		core.ReplyEnded{Header: head(2), Message: replyMsg("a2", "", "", bash)},
		result(2, bash),
		core.TurnEnded{Header: head(2)},
		core.MessageCommitted{Header: head(2), Message: userMsg("u2", "Keep it brief."), Source: core.MessageSourceSteer},
		core.TurnStarted{Header: head(3)},
		core.CompactionEnded{Header: head(3), Compaction: &core.Compaction{Segment: 4, RecapUsage: &recapUsage}},
		core.TurnEnded{Header: head(3)},
		core.TurnStarted{Header: head(4)},
	})
	want := []timeline.RequestOrigin{
		{Prompt: "Read @File #1."},
		{ToolID: contract.ToolRead, Subject: "notes.txt", Recap: "Inspect private notes", ToolResults: 2},
		{Segment: 4},
		{Prompt: "Keep it brief.", ToolID: contract.ToolBash, ToolResults: 1},
		{},
	}
	assertRequestOrigins(t, s, want)
	raw, err := json.Marshal(s.Requests())
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"origin", "Origin", "Read @File", "notes.txt", "Inspect private notes", "Keep it brief", "Private", "private-command", "attachment.txt"} {
		if bytes.Contains(raw, []byte(private)) {
			t.Errorf("usage JSON contains %q: %s", private, raw)
		}
	}
}

func TestRequestOriginsStayWithTheirRunsAndBranches(t *testing.T) {
	q := newSeq()
	head := func(turn models.TurnNumber) core.Header { return turnAt(turn, q.stored()) }
	s := fold([]core.Event{
		core.RunStarted{Header: head(0)},
		core.MessageCommitted{Header: head(0), Message: userMsg("u1", "Original prompt"), Source: core.MessageSourcePrompt},
		core.TurnStarted{Header: head(1)},
		core.TurnEnded{Header: head(1)},
		core.MessageCommitted{Header: head(1), Message: userMsg("u2", "Unsent continuation"), Source: core.MessageSourceFollowUp},
		core.RunEnded{Header: head(1)},
	})
	q.run = "run-2"
	applyAll(s, []core.Event{
		core.RunStarted{Header: head(0)},
		core.MessageCommitted{Header: head(0), Message: userMsg("u3", "Rewound prompt"), Source: core.MessageSourcePrompt},
		core.SessionRewound{Header: head(0), Kept: 1},
		core.TurnStarted{Header: head(1)},
		core.RunEnded{Header: head(1)},
	})
	q.run = "run-3"
	applyAll(s, []core.Event{
		core.RunStarted{Header: head(0)},
		core.TurnStarted{Header: head(1)},
	})
	assertRequestOrigins(t, s, []timeline.RequestOrigin{{Prompt: "Original prompt"}, {}, {}})
}

func assertRequestOrigins(t *testing.T, s *timeline.State, want []timeline.RequestOrigin) {
	t.Helper()
	var got []timeline.RequestOrigin
	for _, row := range s.Requests() {
		got = append(got, row.Origin)
	}
	if !slices.Equal(got, want) {
		t.Errorf("request origins = %+v, want %+v", got, want)
	}
}

func TestRequestOriginIgnoresCallsFromAnEarlierRun(t *testing.T) {
	q := newSeq()
	head := func(turn models.TurnNumber) core.Header { return turnAt(turn, q.stored()) }
	report := call(t, "reused", contract.ToolUpdateSession, map[string]string{"title": "Old report"})
	read := call(t, "reused", contract.ToolRead, map[string]string{"path": "current.txt"})
	old := fold([]core.Event{
		core.RunStarted{Header: head(0)},
		core.TurnStarted{Header: head(1)},
		core.ReplyEnded{Header: head(1), Message: replyMsg("a1", "", "", report)},
	})
	q.run = "run-2"
	start := core.RunStarted{Header: head(0)}
	late := core.ToolResultCommitted{Header: head(1), CallID: "late"}
	late.RunID = "run-1"
	applyAll(old, []core.Event{start, late, core.TurnStarted{Header: head(1)}})
	assertRequestOrigins(t, old, []timeline.RequestOrigin{{}, {}})

	fresh := fold([]core.Event{
		core.RunStarted{Header: head(0)},
		core.TurnStarted{Header: head(1)},
		core.ReplyEnded{Header: head(1), Message: replyMsg("a1", "", "", report)},
		core.RunEnded{Header: head(1)},
	})
	q.run = "run-3"
	applyAll(fresh, []core.Event{
		core.RunStarted{Header: head(0)},
		core.TurnStarted{Header: head(1)},
		core.ReplyEnded{Header: head(1), Message: replyMsg("a2", "", "", read)},
		core.ToolResultCommitted{Header: head(1), CallID: read.ID},
		core.TurnEnded{Header: head(1)},
		core.TurnStarted{Header: head(2)},
	})
	assertRequestOrigins(t, fresh, []timeline.RequestOrigin{{}, {}, {ToolID: contract.ToolRead, Subject: "current.txt", ToolResults: 1}})
}

func TestRequestOriginIncludesQueuedMessagesTogether(t *testing.T) {
	q := newSeq()
	head := func() core.Header { return turnAt(1, q.stored()) }
	file := wording.Said{Words: "[File #1]", Files: []contract.Attachment{{Label: "File #1", Path: "/private/notes.txt", Note: "text"}}}
	s := fold([]core.Event{
		core.RunStarted{Header: head()},
		core.MessageCommitted{Header: head(), Message: userMsg("a", "Check the output"), Source: core.MessageSourceSteer},
		core.MessageCommitted{Header: head(), Message: userMsg("b", "Use this file"), Source: core.MessageSourceSteer},
		core.MessageCommitted{Header: head(), Message: messageOf("c", file), Source: core.MessageSourceSteer},
		core.TurnStarted{Header: turnAt(2, q.stored())},
	})
	assertRequestOrigins(t, s, []timeline.RequestOrigin{{Prompt: "Check the output\nUse this file\n[File #1]"}})
}
