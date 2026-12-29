package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

func TestFileEditsFollowLedgerAcrossRewind(t *testing.T) {
	q := newSeq()
	calls := []models.ToolCall{
		call(t, "create", contract.ToolWrite, contract.WriteArgs{Path: "f", Content: "a\na\n", Append: true}),
		call(t, "other", contract.ToolWrite, contract.WriteArgs{Path: "d/f", Content: "private"}),
		call(t, "scratch", contract.ToolWrite, contract.WriteArgs{Path: "f", Content: "draft"}),
		call(t, "failed", contract.ToolWrite, contract.WriteArgs{Path: "f", Content: "failed"}),
		call(t, "edit", contract.ToolEdit, contract.EditArgs{Path: "f", OldText: "a", NewText: "", ReplaceAll: true}),
		call(t, "append", contract.ToolWrite, contract.WriteArgs{Path: "f", Content: "末尾\n", Append: true}),
		call(t, "bash", contract.ToolBash, contract.BashArgs{Command: "rm d/f"}),
	}
	s := fold([]core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("r", "", "", calls...)}})
	const path = "/w/f"
	for _, c := range calls {
		status := models.ToolResultStatusOK
		meta := map[string]string{contract.MetaPath: path}
		switch c.ID {
		case "create":
			meta[contract.MetaCreated] = "true"
		case "other":
			meta[contract.MetaPath] = "/w/d/f"
			meta[contract.MetaCreated] = "true"
		case "scratch":
			meta[contract.MetaScratchpad] = "true"
		case "failed":
			status = models.ToolResultStatusFailed
		case "bash":
			meta[contract.MetaChanged] = `[{"path":"/w/d/f","deleted":true}]`
		}
		events := q.toolRun(c.ID, c.ToolID, status, "", meta)
		applyAll(s, events[:2])
		if c.ID == "edit" && len(s.FileEdits(path)) != 1 {
			t.Fatal("uncommitted edit in history")
		}
		s.Apply(events[2])
	}
	s.Apply(core.SessionRewound{Header: q.stored(), Kept: 0})
	want := []timeline.FileEdit{
		{Kind: timeline.FileEditCreate, After: "a\na\n"},
		{Kind: timeline.FileEditReplace, Before: "a", After: "", ReplaceAll: true},
		{Kind: timeline.FileEditAppend, After: "末尾\n"},
	}
	if got := s.FileEdits(path); !slices.Equal(got, want) {
		t.Errorf("edits = %+v, want %+v", got, want)
	}
	if got := s.FileEdits("/w/d/f"); !slices.Equal(got, []timeline.FileEdit{{Kind: timeline.FileEditCreate, After: "private"}, {Kind: timeline.FileEditUnknown}}) {
		t.Errorf("other path = %+v", got)
	}
	if got := s.FileEdits("f"); len(got) != 0 {
		t.Errorf("relative path matched %v", got)
	}
}

func TestFileEditsRequireBothSidesOfRewrite(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	const path = "/w/f"
	var want []timeline.FileEdit
	check := func(c models.ToolCall, meta map[string]string, edits ...timeline.FileEdit) {
		t.Helper()
		s.Apply(core.ReplyEnded{Header: q.stored(), Message: replyMsg(models.MessageID(c.ID), "", "", c)})
		applyAll(s, q.toolRun(c.ID, c.ToolID, models.ToolResultStatusOK, "", meta))
		want = append(want, edits...)
		if got := s.FileEdits(path); !slices.Equal(got, want) {
			t.Fatalf("after %s edits = %+v, want %+v", c.ID, got, want)
		}
	}
	write := func(id models.ToolCallID, text string) models.ToolCall {
		return call(t, id, contract.ToolWrite, contract.WriteArgs{Path: "f", Content: text})
	}
	file := map[string]string{contract.MetaPath: path}
	unknown := timeline.FileEdit{Kind: timeline.FileEditUnknown}
	check(write("overwrite", "one"), file, unknown)
	check(write("clear", ""), file, timeline.FileEdit{Kind: timeline.FileEditRewrite, Before: "one", After: ""})
	check(write("fill", "two"), file, timeline.FileEdit{Kind: timeline.FileEditRewrite, Before: "", After: "two"})
	check(call(t, "shell", contract.ToolBash, contract.BashArgs{Command: "sed -i s/two/three/ f"}),
		map[string]string{contract.MetaChanged: `[{"path":"/w/f"}]`}, unknown)
	check(write("after-shell", "four"), file, unknown)
	check(call(t, "missing-edit", contract.ToolEdit, map[string]string{"path": "f", "old_text": "four"}), file, unknown)
	check(write("after-edit", "five"), file, unknown)
	check(call(t, "missing-write", contract.ToolWrite, map[string]string{"path": "f"}), file, unknown)
	check(write("after-missing", "six"), file, unknown)
	check(call(t, "truncated", contract.ToolBash, contract.BashArgs{Command: "make"}),
		map[string]string{contract.MetaChanged: `[{"path":"/w/a"}]`, contract.MetaChangedMore: "1"})
	check(write("after-truncated", "seven"), file, unknown)
	timedOut := call(t, "timeout", contract.ToolBash, contract.BashArgs{Command: "make"})
	s.Apply(core.ReplyEnded{Header: q.stored(), Message: replyMsg("timeout-reply", "", "", timedOut)})
	applyAll(s, q.toolRun(timedOut.ID, contract.ToolBash, models.ToolResultStatusFailed, "Timed out", map[string]string{contract.MetaChanged: `[{"path":"/w/f"}]`}))
	check(write("after-timeout", "eight"), file, unknown)
}

// A change whose result was lost names no file, so the next write of a file is
// not compared with the text before it. A read changes nothing.
func TestALostChangeLeavesTheNextWriteUnknown(t *testing.T) {
	const path = "/w/f"
	for tool, want := range map[string]timeline.FileEdit{
		contract.ToolWrite: {Kind: timeline.FileEditUnknown},
		contract.ToolEdit:  {Kind: timeline.FileEditUnknown},
		contract.ToolBash:  {Kind: timeline.FileEditUnknown},
		contract.ToolRead:  {Kind: timeline.FileEditRewrite, Before: "one", After: "two"},
	} {
		for _, ended := range []bool{true, false} {
			q := newSeq()
			first := call(t, "first", contract.ToolWrite, contract.WriteArgs{Path: "f", Content: "one"})
			lost := call(t, "lost", tool, map[string]string{"path": "f"})
			last := call(t, "last", contract.ToolWrite, contract.WriteArgs{Path: "f", Content: "two"})
			s := fold([]core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("r", "", "", first, lost, last)}})
			applyAll(s, q.toolRun("first", contract.ToolWrite, models.ToolResultStatusOK, "", map[string]string{contract.MetaPath: path, contract.MetaCreated: "true"}))
			ran := q.toolRun("lost", tool, models.ToolResultStatusOK, "", nil)[:2]
			if !ended {
				ran = ran[:1]
			}
			applyAll(s, append(ran, lostResult(q, "lost")))
			applyAll(s, q.toolRun("last", contract.ToolWrite, models.ToolResultStatusOK, "", map[string]string{contract.MetaPath: path}))
			if got := s.FileEdits(path); len(got) != 2 || got[1] != want {
				t.Errorf("after a lost %s, ended %v: %+v, want %+v last", tool, ended, got, want)
			}
		}
	}
}
