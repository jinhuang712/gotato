package timeline_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

func plainRun(q *seq) []gotato.Event {
	return []gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.MessageCommitted{Header: q.stored(), Message: userMsg("u1", "hello"), Source: gotato.MessageSourcePrompt},
		gotato.TurnStarted{Header: q.stored()},
		gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "hi "},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "there"},
		gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "hi there", ""), Model: "m1", StopReason: models.StopReasonEndTurn},
		gotato.TurnEnded{Header: q.stored(), Usage: models.Usage{InputTokens: 10, OutputTokens: 2}},
		gotato.RunEnded{Header: q.stored(), Status: gotato.RunStatusCompleted, Turns: 1, Usage: models.Usage{InputTokens: 10, OutputTokens: 2}},
	}
}

func TestPlainRun(t *testing.T) {
	q := newSeq()
	s := fold(plainRun(q))
	wantKinds(t, s, timeline.ItemUser, timeline.ItemReply)
	user, reply := s.Items()[0], s.Items()[1]
	if user.Text != "hello" || user.Source != string(gotato.MessageSourcePrompt) {
		t.Fatalf("user item = %+v", user)
	}
	if reply.Text != "hi there" || reply.Streaming || reply.Model != "m1" {
		t.Fatalf("reply item = %+v", reply)
	}
	if s.Head() != q.number {
		t.Fatalf("Head = %d, want %d", s.Head(), q.number)
	}
	run := s.Run()
	if run.ID != "run-1" || run.Running || run.Status != gotato.RunStatusCompleted || run.Turns != 1 || run.Activity != timeline.ActivityIdle {
		t.Fatalf("run = %+v", run)
	}
	if s.Usage().OutputTokens != 2 {
		t.Fatalf("usage = %+v", s.Usage())
	}
}

func TestThinkingTextAndTwoTools(t *testing.T) {
	q := newSeq()
	calls := []models.ToolCall{
		call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "a.go"}),
		call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "go test ./...\necho done"}),
	}
	events := []gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.MessageCommitted{Header: q.stored(), Message: userMsg("u1", "fix it"), Source: gotato.MessageSourcePrompt},
		gotato.TurnStarted{Header: q.stored()},
		gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"},
	}
	start := q.at
	events = append(events,
		gotato.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "let me "},
		gotato.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "look"},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Reading."},
	)
	firstText := q.at
	events = append(events, gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "Reading.", "let me look", calls...), Model: "m1"})
	events = append(events, toolRun(q, "c1", contract.ToolRead, models.ToolResultStatusOK, "package a", nil)...)
	events = append(events, toolRun(q, "c2", contract.ToolBash, models.ToolResultStatusOK, "ok", nil)...)
	s := fold(events)

	wantKinds(t, s, timeline.ItemUser, timeline.ItemThinking, timeline.ItemReply, timeline.ItemTool, timeline.ItemTool)
	items := s.Items()
	thinking := items[1]
	if thinking.Text != "let me look" || thinking.Streaming || thinking.Elapsed != firstText.Sub(start) {
		t.Fatalf("thinking = %+v, want elapsed %v", thinking, firstText.Sub(start))
	}
	read, bash := items[3].Tool, items[4].Tool
	if read.CallID != "c1" || read.Summary != "a.go" || read.State != timeline.ToolOK || items[3].Text != "package a" {
		t.Fatalf("read = %+v text %q", read, items[3].Text)
	}
	if bash.Summary != "go test ./..." || bash.Elapsed != 250*time.Millisecond || bash.Started.IsZero() {
		t.Fatalf("bash = %+v", bash)
	}
	if got := ids(items); len(slices.Compact(slices.Sorted(slices.Values(got)))) != len(got) {
		t.Fatalf("item IDs not unique: %v", got)
	}
}

func TestToolLifecycle(t *testing.T) {
	q := newSeq()
	c := call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "make"})
	events := []gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", c)},
	}
	s := fold(events)
	wantKinds(t, s, timeline.ItemTool)
	tool := s.Items()[0].Tool
	if tool.State != timeline.ToolPending || string(tool.Args) != string(c.Arguments) {
		t.Fatalf("pending tool = %+v", tool)
	}
	s.Apply(gotato.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash})
	if tool.State != timeline.ToolRunning {
		t.Fatalf("state = %s, want running", tool.State)
	}
	s.Apply(gotato.ToolProgress{Header: q.delta(), CallID: "c1", Text: "step 1\n"})
	s.Apply(gotato.ToolProgress{Header: q.delta(), CallID: "c1", Text: "step 2\n"})
	if tool.Output != "step 1\nstep 2\n" {
		t.Fatalf("output = %q", tool.Output)
	}
	s.Apply(gotato.ToolEnded{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusFailed, ElapsedMS: 1500})
	s.Apply(gotato.ToolResultCommitted{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusFailed,
		Message: resultMsg("r1", "c1", models.ToolResultStatusFailed, "exit 2", map[string]string{contract.MetaExitCode: "2"})})
	if tool.State != timeline.ToolFailed || tool.Elapsed != 1500*time.Millisecond || s.Items()[0].Text != "exit 2" || tool.Metadata[contract.MetaExitCode] != "2" {
		t.Fatalf("failed tool = %+v text %q", tool, s.Items()[0].Text)
	}
}

func TestToolOutputKeepsTail(t *testing.T) {
	q := newSeq()
	s := fold([]gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "yes"}))},
		gotato.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash},
	})
	chunk := string(make([]byte, 1000))
	for range 20 {
		s.Apply(gotato.ToolProgress{Header: q.delta(), CallID: "c1", Text: chunk})
	}
	s.Apply(gotato.ToolProgress{Header: q.delta(), CallID: "c1", Text: "END"})
	out := s.Items()[0].Tool.Output
	if len(out) > timeline.MaxOutputBytes || out[len(out)-3:] != "END" {
		t.Fatalf("output len %d, tail %q", len(out), out[len(out)-3:])
	}
}

func TestSpilledResult(t *testing.T) {
	q := newSeq()
	events := []gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "big.log"}))},
		gotato.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolRead},
		gotato.ToolEnded{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusOK},
		gotato.ToolResultSpilled{Header: q.stored(), CallID: "c1", ToolID: contract.ToolRead, Bytes: 99999},
	}
	s := fold(events)
	if !s.Items()[0].Tool.Spilled {
		t.Fatal("tool not marked spilled")
	}
}

func TestCutOffReply(t *testing.T) {
	q := newSeq()
	s := fold([]gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "I will"},
		gotato.ReplyCutOff{Header: q.stored(), Message: replyMsg("a1", "I will", "")},
		gotato.MessageCommitted{Header: q.stored(), Message: userMsg("u2", "stop, do X"), Source: gotato.MessageSourceInterrupt},
	})
	wantKinds(t, s, timeline.ItemReply, timeline.ItemUser)
	reply := s.Items()[0]
	if !reply.CutOff || reply.Streaming || reply.Text != "I will" {
		t.Fatalf("cut-off reply = %+v", reply)
	}
	if s.Items()[1].Source != string(gotato.MessageSourceInterrupt) {
		t.Fatalf("interrupt source = %q", s.Items()[1].Source)
	}
}

func TestNoticeCompactionAndRunEnd(t *testing.T) {
	q := newSeq()
	notice := models.Message{ID: "n1", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: "time_away"},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "2 hours passed"}}}
	s := fold([]gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.NoticeCommitted{Header: q.stored(), Message: notice},
		gotato.CompactionStarted{Header: q.stored(), Why: gotato.CompactionWhyPastCeiling},
		gotato.CompactionEnded{Header: q.stored(), Why: gotato.CompactionWhyPastCeiling, Compaction: &gotato.Compaction{ReplacedMessages: 4}},
		gotato.RunEnded{Header: q.stored(), Status: gotato.RunStatusFailed, Cause: models.CodeModelFailure},
	})
	wantKinds(t, s, timeline.ItemNotice, timeline.ItemCompaction, timeline.ItemRunEnd)
	items := s.Items()
	if items[0].NoticeKind != "time_away" || items[0].Text != "2 hours passed" {
		t.Fatalf("notice = %+v", items[0])
	}
	if items[1].Compaction == nil || items[1].Compaction.ReplacedMessages != 4 {
		t.Fatalf("compaction = %+v", items[1])
	}
	if items[2].Status != gotato.RunStatusFailed || items[2].Cause != models.CodeModelFailure {
		t.Fatalf("run end = %+v", items[2])
	}
}

func TestToolSummaries(t *testing.T) {
	long := strings.Repeat("é", 2*timeline.MaxSummaryRunes)
	cases := []struct {
		tool string
		args any
		want string
	}{
		{contract.ToolRead, contract.ReadArgs{Path: "/w/a.go"}, "/w/a.go"},
		{contract.ToolWrite, contract.WriteArgs{Path: "b.go", Content: "x"}, "b.go"},
		{contract.ToolEdit, contract.EditArgs{Path: "c.go"}, "c.go"},
		{contract.ToolBash, contract.BashArgs{Command: "ls\npwd"}, "ls"},
		{contract.ToolBash, contract.BashArgs{Command: long}, strings.Repeat("é", timeline.MaxSummaryRunes)},
		{contract.ToolLoadSkill, contract.LoadSkillArgs{Name: "go"}, "go"},
		{"other", map[string]string{"path": "x"}, ""},
	}
	for _, c := range cases {
		q := newSeq()
		s := fold([]gotato.Event{gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", c.tool, c.args))}})
		if got := s.Items()[0].Tool.Summary; got != c.want {
			t.Errorf("%s summary = %q, want %q", c.tool, got, c.want)
		}
	}
}

func TestAToolCallOfARunThatEndedIsNotRunning(t *testing.T) {
	cases := []struct {
		status gotato.RunStatus
		want   timeline.ToolState
	}{
		{gotato.RunStatusFailed, timeline.ToolFailed},
		{gotato.RunStatusCanceled, timeline.ToolCanceled},
	}
	for _, c := range cases {
		q := newSeq()
		s := fold([]gotato.Event{
			gotato.RunStarted{Header: q.stored()},
			gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "",
				call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "sleep 60"}),
				call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "true"}))},
			gotato.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash},
			gotato.RunEnded{Header: q.stored(), Status: c.status},
		})
		started, waiting := s.Items()[0].Tool, s.Items()[1].Tool
		if started.State != c.want || waiting.State != c.want {
			t.Fatalf("after a Run ended %s its calls are %s and %s, want %s", c.status, started.State, waiting.State, c.want)
		}
		// A result stored after the Run's end still says how the call ended.
		meta := map[string]string{contract.MetaInterrupted: "true"}
		s.Apply(gotato.ToolResultCommitted{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusFailed,
			Message: resultMsg("r1", "c1", models.ToolResultStatusFailed, "stopped", meta)})
		if started.State != timeline.ToolFailed || started.Metadata[contract.MetaInterrupted] != "true" {
			t.Fatalf("after its late result the call is %s with %v", started.State, started.Metadata)
		}
	}
}
