package timeline_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

func plainRun(q *seq) []core.Event {
	return []core.Event{
		core.RunStarted{Header: q.stored()},
		core.MessageCommitted{Header: q.stored(), Message: userMsg("u1", "hello"), Source: core.MessageSourcePrompt},
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "hi "},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "there"},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "hi there", ""), Model: "m1", StopReason: models.StopReasonEndTurn},
		core.TurnEnded{Header: q.stored(), Usage: models.Usage{InputTokens: 10, OutputTokens: 2}},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted, Turns: 1, Usage: models.Usage{InputTokens: 10, OutputTokens: 2}},
	}
}

func TestPlainRun(t *testing.T) {
	q := newSeq()
	s := fold(plainRun(q))
	wantKinds(t, s, timeline.ItemUser, timeline.ItemReply)
	user, reply := s.Items()[0], s.Items()[1]
	if user.Text != "hello" || user.Source != core.MessageSourcePrompt {
		t.Fatalf("user item = %+v", user)
	}
	if reply.Text != "hi there" || reply.Streaming || reply.Model != "m1" {
		t.Fatalf("reply item = %+v", reply)
	}
	if s.Head() != q.number {
		t.Fatalf("Head = %d, want %d", s.Head(), q.number)
	}
	run := s.Run()
	if run.ID != "run-1" || run.Running || run.Status != core.RunStatusCompleted || run.Turns != 1 || run.Activity != timeline.ActivityIdle {
		t.Fatalf("run = %+v", run)
	}
	if used := timeline.Sum(s.Requests()); used.OutputTokens != 2 {
		t.Fatalf("usage = %+v", used)
	}
}

func TestThinkingTextAndTwoTools(t *testing.T) {
	q := newSeq()
	calls := []models.ToolCall{
		call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "a.go"}),
		call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "go test ./...\necho done"}),
	}
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.MessageCommitted{Header: q.stored(), Message: userMsg("u1", "fix it"), Source: core.MessageSourcePrompt},
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
	}
	start := q.at
	events = append(events,
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "let me "},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "look"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Reading."},
	)
	firstText := q.at
	events = append(events, core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "Reading.", "let me look", calls...), Model: "m1"})
	events = append(events, q.toolRun("c1", contract.ToolRead, models.ToolResultStatusOK, "package a", nil)...)
	events = append(events, q.toolRun("c2", contract.ToolBash, models.ToolResultStatusOK, "ok", nil)...)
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
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", c)},
	}
	s := fold(events)
	wantKinds(t, s, timeline.ItemTool)
	tool := s.Items()[0].Tool
	if tool.State != timeline.ToolPending || !bytes.Equal(tool.Args, c.Arguments) {
		t.Fatalf("pending tool = %+v", tool)
	}
	s.Apply(core.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash})
	if tool.State != timeline.ToolRunning {
		t.Fatalf("state = %s, want running", tool.State)
	}
	s.Apply(core.ToolProgress{Header: q.delta(), CallID: "c1", Text: "step 1\n"})
	s.Apply(core.ToolProgress{Header: q.delta(), CallID: "c1", Text: "step 2\n"})
	if tool.Output != "step 1\nstep 2\n" {
		t.Fatalf("output = %q", tool.Output)
	}
	s.Apply(core.ToolEnded{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusFailed, ElapsedMS: 1500})
	s.Apply(core.ToolResultCommitted{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusFailed,
		Message: resultMsg("r1", "c1", models.ToolResultStatusFailed, "exit 2", map[string]string{contract.MetaExitCode: "2"})})
	if tool.State != timeline.ToolFailed || tool.Elapsed != 1500*time.Millisecond || s.Items()[0].Text != "exit 2" || tool.Metadata[contract.MetaExitCode] != "2" {
		t.Fatalf("failed tool = %+v text %q", tool, s.Items()[0].Text)
	}
}

func TestToolResultCommittedReadsCurrentAndLegacyContent(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		q := newSeq()
		s := fold([]core.Event{
			core.RunStarted{Header: q.stored()},
			core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "a.go"}))},
		})
		m := resultMsg("r1", "c1", models.ToolResultStatusOK, "package a", nil)
		if !legacy {
			m.Parts, m.ToolResult.Content = m.ToolResult.Content, nil
		}
		s.Apply(core.ToolResultCommitted{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusOK, Message: m})
		if items := s.Items(); len(items) != 1 || items[0].Text != "package a" {
			t.Errorf("legacy=%v: items = %+v, want one tool with text package a", legacy, items)
		}
	}
}

// A result that is JSON alone, as an MCP server may answer, is text to read.
func TestAResultThatIsJSONIsShown(t *testing.T) {
	q := newSeq()
	m := resultMsg("r1", "c1", models.ToolResultStatusOK, `{"n":1}`, nil)
	m.ToolResult.Content[0].Kind = models.ContentKindJSON
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", "server.count", struct{}{}))},
		core.ToolResultCommitted{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusOK, Message: m},
	})
	if items := s.Items(); len(items) != 1 || items[0].Text != `{"n":1}` {
		t.Errorf("items = %+v, want the JSON as the result's text", items)
	}
}

func TestToolOutputKeepsTail(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "yes"}))},
		core.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash},
	})
	chunk := string(make([]byte, 1000))
	for range 20 {
		s.Apply(core.ToolProgress{Header: q.delta(), CallID: "c1", Text: chunk})
	}
	s.Apply(core.ToolProgress{Header: q.delta(), CallID: "c1", Text: "END"})
	out := s.Items()[0].Tool.Output
	if len(out) > timeline.MaxOutputBytes || out[len(out)-3:] != "END" {
		t.Fatalf("output len %d, tail %q", len(out), out[len(out)-3:])
	}
}

func TestSpilledResult(t *testing.T) {
	q := newSeq()
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "big.log"}))},
		core.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolRead},
		core.ToolEnded{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusOK},
		core.ToolResultSpilled{Header: q.stored(), CallID: "c1", ToolID: contract.ToolRead, Bytes: 99999},
	}
	s := fold(events)
	if !s.Items()[0].Tool.Spilled {
		t.Fatal("tool not marked spilled")
	}
}

func TestCutOffReply(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "I will"},
		core.ReplyCutOff{Header: q.stored(), Message: replyMsg("a1", "I will", "")},
		core.NoticeCommitted{Header: q.stored(), Message: models.Message{ID: "n1", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: core.NoticeReplyCutOff, Source: models.NoticeSourceGotato},
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "The reply above was cut off here due to user interrupt."}}}},
		core.MessageCommitted{Header: q.stored(), Message: userMsg("u2", "stop, do X"), Source: core.MessageSourceInterrupt},
	})
	// The person reads what the model is told: the reply as far as it got,
	// then the line that says why it stops there.
	wantKinds(t, s, timeline.ItemReply, timeline.ItemNotice, timeline.ItemUser)
	reply := s.Items()[0]
	if !reply.CutOff || reply.Streaming || reply.Text != "I will" {
		t.Fatalf("cut-off reply = %+v", reply)
	}
	if told := s.Items()[1]; told.NoticeKind != core.NoticeReplyCutOff || told.Text != "The reply above was cut off here due to user interrupt." {
		t.Fatalf("notice of the cut = %+v", told)
	}
	if s.Items()[2].Source != core.MessageSourceInterrupt {
		t.Fatalf("interrupt source = %q", s.Items()[2].Source)
	}
}

// The Message of a reply that was cut off holds no reasoning, since the model
// is not given it again. The person keeps what they read of it.
func TestACutOffReplyKeepsItsThinking(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "I think about it"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "I will"},
		core.ReplyCutOff{Header: q.stored(), Message: replyMsg("a1", "I will", "")},
	})
	wantKinds(t, s, timeline.ItemThinking, timeline.ItemReply)
	if thinking := s.Items()[0]; thinking.Text != "I think about it" || thinking.Streaming {
		t.Errorf("the thinking of a cut-off reply = %+v, want it whole and ended", thinking)
	}
}

func TestNoticeCompactionAndRunEnd(t *testing.T) {
	q := newSeq()
	notice := models.Message{ID: "n1", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: "time_away"},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "2 hours passed"}}}
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.NoticeCommitted{Header: q.stored(), Message: notice},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyPastCeiling},
		core.CompactionEnded{Header: q.stored(), Why: core.CompactionWhyPastCeiling, Compaction: &core.Compaction{ReplacedMessages: 4}},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusFailed, Cause: models.CodeModelFailure},
	})
	wantKinds(t, s, timeline.ItemNotice, timeline.ItemCompaction, timeline.ItemRunEnd)
	items := s.Items()
	if items[0].NoticeKind != "time_away" || items[0].Text != "2 hours passed" {
		t.Fatalf("notice = %+v", items[0])
	}
	if items[1].Compaction == nil || items[1].Compaction.ReplacedMessages != 4 {
		t.Fatalf("compaction = %+v", items[1])
	}
	if items[2].Status != core.RunStatusFailed || items[2].Cause != models.CodeModelFailure {
		t.Fatalf("run end = %+v", items[2])
	}
}

func TestWorkspaceContextNoticeIsHiddenFromTimelineItems(t *testing.T) {
	q := newSeq()
	ws := models.Message{ID: "n-ws", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: contract.LetterWorkspaceContext},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "<workspace>\n/repo\n</workspace>"}}}
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.MessageCommitted{Header: q.stored(), Message: userMsg("u1", "hi"), Source: core.MessageSourcePrompt},
		core.NoticeCommitted{Header: q.stored(), Message: ws},
	})
	wantKinds(t, s, timeline.ItemUser)
}

func TestToolSummaries(t *testing.T) {
	long := strings.Repeat("é", 2*timeline.MaxSummaryRunes)
	cases := []struct {
		tool string
		args any
		want string
	}{
		{contract.ToolRead, contract.ReadArgs{Path: "/w/a.go"}, "/w/a.go"},
		{contract.ToolView, contract.ViewArgs{Path: "/w/e.png", Region: &contract.ViewRegion{Right: 50, Bottom: 50}}, "/w/e.png"},
		{contract.ToolWrite, contract.WriteArgs{Path: "b.go", Content: "x"}, "b.go"},
		{contract.ToolEdit, contract.EditArgs{Path: "c.go"}, "c.go"},
		{contract.ToolBash, contract.BashArgs{Command: "ls\npwd"}, "ls"},
		{contract.ToolBash, contract.BashArgs{Command: long}, strings.Repeat("é", timeline.MaxSummaryRunes)},
		{contract.ToolWebSearch, contract.WebSearchArgs{Query: "potato\nprices"}, "potato"},
		{contract.ToolWebFetch, contract.WebFetchArgs{URL: "https://example.org/a"}, "https://example.org/a"},
		{contract.ToolLoadSkill, map[string]string{"name": "go"}, "go"},
		{contract.SkillTool("go"), map[string]string{}, "go"},
		{contract.ToolMCPSearch, map[string]string{"server": "ops"}, "ops"},
		{contract.ToolMCPSearch, map[string]string{"query": "incident"}, "incident"},
		{contract.ToolCallTool, map[string]string{"tool": "ops.status"}, "ops.status"},
		{models.PickToolName, map[string]string{"query": "refund an order\nby its number"}, "refund an order"},
		{contract.ToolRemember, contract.RememberArgs{ID: "owner", Body: "Write the owner first.\nAlways."}, "Write the owner first."},
		{contract.ToolRemember, contract.RememberArgs{ID: "owner", Action: contract.ProposalActionDisable}, "owner"},
		{"other", map[string]string{"path": "x"}, ""},
	}
	for _, c := range cases {
		q := newSeq()
		s := fold([]core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", call(t, "c1", c.tool, c.args))}})
		if got := s.Items()[0].Tool.Summary; got != c.want {
			t.Errorf("%s summary = %q, want %q", c.tool, got, c.want)
		}
	}
}

func TestAToolCallOfARunThatEndedIsNotRunning(t *testing.T) {
	cases := []struct {
		status core.RunStatus
		want   timeline.ToolState
	}{
		{core.RunStatusFailed, timeline.ToolFailed},
		{core.RunStatusCanceled, timeline.ToolCanceled},
	}
	for _, c := range cases {
		q := newSeq()
		s := fold([]core.Event{
			core.RunStarted{Header: q.stored()},
			core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "",
				call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "sleep 60"}),
				call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "true"}))},
			core.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash},
			core.RunEnded{Header: q.stored(), Status: c.status},
		})
		started, waiting := s.Items()[0].Tool, s.Items()[1].Tool
		if started.State != c.want || waiting.State != c.want {
			t.Fatalf("after a Run ended %s its calls are %s and %s, want %s", c.status, started.State, waiting.State, c.want)
		}
		if started.Interrupted || waiting.Interrupted {
			t.Fatalf("a Run that ended %s with no cause marks a call as interrupted", c.status)
		}
		// A result stored after the Run's end still says how the call ended.
		meta := map[string]string{contract.MetaExitCode: "1"}
		s.Apply(core.ToolResultCommitted{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusFailed,
			Message: resultMsg("r1", "c1", models.ToolResultStatusFailed, "stopped", meta)})
		if started.State != timeline.ToolFailed || started.Metadata[contract.MetaExitCode] != "1" {
			t.Fatalf("after its late result the call is %s with %v", started.State, started.Metadata)
		}
	}
}

// A call that was running when its Run ended as interrupted is marked
// interrupted, and one that had not started is only failed.
func TestACallOfAnInterruptedRunIsMarked(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "",
			call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "sleep 60"}),
			call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "true"}))},
		core.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusFailed, Cause: contract.CauseInterrupted},
	})
	started, waiting := s.Items()[0].Tool, s.Items()[1].Tool
	if started.State != timeline.ToolFailed || !started.Interrupted {
		t.Fatalf("the call that ran is %s, interrupted %v", started.State, started.Interrupted)
	}
	if waiting.State != timeline.ToolFailed || waiting.Interrupted {
		t.Fatalf("the call that never started is %s, interrupted %v", waiting.State, waiting.Interrupted)
	}
}

// The result that settles a call of a stopped Instance marks it interrupted,
// and one of a call that never started does not.
func TestASettledCallIsMarkedInterrupted(t *testing.T) {
	q := newSeq()
	settled := func(call models.ToolCallID, executed bool) core.Event {
		result := &models.ToolResult{CallID: call, Status: models.ToolResultStatusFailed, Code: contract.CauseInterrupted, Executed: executed}
		return core.ToolResultCommitted{Header: q.stored(), CallID: call, Status: result.Status,
			Message: models.Message{ID: models.MessageID("r-" + call), Role: models.RoleToolResult, ToolResult: result}}
	}
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "",
			call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "sleep 60"}),
			call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "true"}))},
		core.ToolStarted{Header: q.stored(), CallID: "c1", ToolID: contract.ToolBash},
		settled("c1", true),
		settled("c2", false),
		core.RunEnded{Header: q.stored(), Status: core.RunStatusFailed, Cause: contract.CauseInterrupted},
	})
	started, waiting := s.Items()[0].Tool, s.Items()[1].Tool
	if started.State != timeline.ToolFailed || !started.Interrupted {
		t.Errorf("the call that ran is %s, interrupted %v", started.State, started.Interrupted)
	}
	if waiting.State != timeline.ToolFailed || waiting.Interrupted {
		t.Errorf("the call that never started is %s, interrupted %v", waiting.State, waiting.Interrupted)
	}
}
