package timeline_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

func updateRun(t *testing.T, q *seq, update contract.SessionUpdate, status core.RunStatus) []core.Event {
	t.Helper()
	c := call(t, models.ToolCallID("u-"+string(q.run)), contract.ToolUpdateSession, update)
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: models.MessageID("a-" + string(q.run))},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg(models.MessageID("a-"+string(q.run)), "", "", c)},
	}
	events = append(events, toolRun(q, c.ID, contract.ToolUpdateSession, models.ToolResultStatusOK, "ok", nil)...)
	return append(events, core.RunEnded{Header: q.stored(), Status: status})
}

// A report shows once update_session accepted it, and stays as the Agent
// reported it: a Run that ends rewrites no step, and a Run that starts keeps
// the status.
func TestUpdateSessionKeepsWhatTheAgentReported(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	update := contract.SessionUpdate{Title: "Fix tests", Status: "reading", Steps: []contract.Step{
		{Label: "read", State: contract.StepDone},
		{Label: "fix", State: contract.StepInProgress},
		{Label: "check", State: contract.StepPending},
	}}
	events := updateRun(t, q, update, core.RunStatusCompleted)
	applyAll(s, events[:3])
	if m := s.Semantic(); m.Title != "" || m.Status != "" || len(m.Steps) != 0 {
		t.Fatalf("a report with no result yet shows: %+v", m)
	}
	applyAll(s, events[3:])
	if len(s.Items()) != 0 {
		t.Fatalf("update_session made items: %v", kinds(s.Items()))
	}
	m := s.Semantic()
	if m.Title != "Fix tests" || m.Status != "reading" || len(m.Steps) != 3 || m.Done() != 1 {
		t.Fatalf("semantic = %+v", m)
	}
	if got := m.Steps[1].State; got != timeline.StepInProgress {
		t.Fatalf("completed Run turned the step in progress into %s", got)
	}

	// The next Run keeps the status, and a failure leaves the steps as reported.
	q.run = "run-2"
	update = contract.SessionUpdate{Steps: []contract.Step{{Label: "more", State: contract.StepInProgress}}}
	events = updateRun(t, q, update, core.RunStatusFailed)
	s.Apply(events[0])
	if m := s.Semantic(); m.Status != "reading" || m.Title != "Fix tests" || len(m.Steps) != 3 {
		t.Fatalf("after run start semantic = %+v", m)
	}
	applyAll(s, events[1:])
	m = s.Semantic()
	if m.Title != "Fix tests" || m.Status != "reading" || len(m.Steps) != 1 || m.Steps[0].State != timeline.StepInProgress {
		t.Fatalf("after failed Run semantic = %+v", m)
	}
	wantKinds(t, s, timeline.ItemRunEnd)
}

// An empty list of steps clears the list, and a report with no list keeps it.
func TestAnEmptyListClearsTheSteps(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	report := func(run models.RunID, update contract.SessionUpdate) int {
		q.run = run
		applyAll(s, updateRun(t, q, update, core.RunStatusCompleted))
		return len(s.Semantic().Steps)
	}
	if n := report("run-1", contract.SessionUpdate{Steps: []contract.Step{{Label: "a", State: contract.StepDone}}}); n != 1 {
		t.Fatalf("%d steps show, want 1", n)
	}
	if n := report("run-2", contract.SessionUpdate{Status: "reading"}); n != 1 {
		t.Errorf("a report with no list left %d steps, want 1", n)
	}
	if n := report("run-3", contract.SessionUpdate{Steps: []contract.Step{}}); n != 0 {
		t.Errorf("an empty list left %d steps", n)
	}
}

// A report update_session refused, and one whose result never comes, change
// nothing the window shows.
func TestARefusedReportChangesNothing(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	applyAll(s, updateRun(t, q, contract.SessionUpdate{Title: "T", Status: "kept",
		Steps: []contract.Step{{Label: "a", State: contract.StepPending}}}, core.RunStatusCompleted))
	q.run = "run-2"
	refused := call(t, "u-refused", contract.ToolUpdateSession, contract.SessionUpdate{Title: strings.Repeat("x", 100), Status: "refused",
		Steps: []contract.Step{{Label: "a", State: contract.StepInProgress}, {Label: "b", State: contract.StepInProgress}}})
	lost := call(t, "u-lost", contract.ToolUpdateSession, contract.SessionUpdate{Title: "Lost", Status: "lost"})
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", refused, lost)},
	}
	events = append(events, toolRun(q, refused.ID, contract.ToolUpdateSession, models.ToolResultStatusFailed, "", nil)...)
	events = append(events, core.RunEnded{Header: q.stored(), Status: core.RunStatusCanceled})
	applyAll(s, events)
	m := s.Semantic()
	if m.Title != "T" || m.Status != "kept" || len(m.Steps) != 1 || m.Steps[0].State != timeline.StepPending {
		t.Fatalf("after a refused report semantic = %+v", m)
	}
}

func TestUpdateSessionBadArgs(t *testing.T) {
	q := newSeq()
	bad := models.ToolCall{ID: "c1", ToolID: contract.ToolUpdateSession, Arguments: []byte(`{"title":`)}
	events := []core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("a0", "", "", call(t, "c0", contract.ToolUpdateSession, contract.SessionUpdate{Title: "T"}))}}
	events = append(events, toolRun(q, "c0", contract.ToolUpdateSession, models.ToolResultStatusOK, "Noted.", nil)...)
	events = append(events, core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", bad)})
	events = append(events, toolRun(q, "c1", contract.ToolUpdateSession, models.ToolResultStatusOK, "Noted.", nil)...)
	s := fold(events)
	if s.Semantic().Title != "T" || len(s.Items()) != 0 {
		t.Fatalf("semantic = %+v items %v", s.Semantic(), kinds(s.Items()))
	}
}

func TestQueue(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	s.Apply(core.RunStarted{Header: q.stored()})
	s.NoteQueued("m1", "also do Y")
	s.Apply(core.MessageQueued{Header: q.stored(), MessageID: "m1", Source: core.MessageSourceSteer})
	s.Apply(core.MessageQueued{Header: q.stored(), MessageID: "m2", Source: core.MessageSourceFollowUp})
	s.NoteQueued("m2", "then Z")
	s.Apply(core.MessageQueued{Header: q.stored(), MessageID: "m3", Source: core.MessageSourceFollowUp})
	queue := s.Queue()
	if len(queue) != 3 || queue[0].Text != "also do Y" || queue[1].Text != "then Z" || queue[2].Text != "" || queue[0].Source != core.MessageSourceSteer {
		t.Fatalf("queue = %+v", queue)
	}
	s.Apply(core.MessageCommitted{Header: q.stored(), Message: userMsg("m1", "also do Y"), Source: core.MessageSourceSteer})
	s.Apply(core.MessageDropped{Header: q.stored(), MessageID: "m2", Source: core.MessageSourceFollowUp, Why: "run_ended"})
	s.Apply(core.MessageRejected{Header: q.stored(), MessageID: "m4", Source: core.MessageSourceSteer, Why: "queue_full"})
	if got := s.Queue(); len(got) != 1 || got[0].ID != "m3" {
		t.Fatalf("queue = %+v", got)
	}
	dropped := s.Dropped()
	if len(dropped) != 2 || dropped[0].ID != "m2" || dropped[0].Text != "then Z" || dropped[0].Why != "run_ended" || dropped[1].Why != "queue_full" {
		t.Fatalf("dropped = %+v", dropped)
	}
	s.Apply(core.MessageDropped{Header: q.stored(), MessageID: "m3", Source: core.MessageSourceFollowUp, Why: "withdrawn"})
	if len(s.Queue()) != 0 || len(s.Dropped()) != 2 {
		t.Fatalf("after m3 was taken back: queue %+v, dropped %+v", s.Queue(), s.Dropped())
	}
	wantKinds(t, s, timeline.ItemUser)
}

// A message with a file that is dropped keeps the file, to be sent again.
func TestADroppedMessageKeepsItsFiles(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	file := contract.Attachment{Label: "File #1", Path: "/tmp/a.txt"}
	s.NoteQueued("m1", contract.JoinAttachments("read [File #1]", []contract.Attachment{file}))
	s.Apply(core.MessageQueued{Header: q.stored(), MessageID: "m1", Source: core.MessageSourceSteer})
	s.Apply(core.MessageDropped{Header: q.stored(), MessageID: "m1", Source: core.MessageSourceSteer, Why: "run_ended"})
	if got := s.Dropped(); len(got) != 1 || got[0].Text != "read [File #1]" || len(got[0].Files) != 1 {
		t.Errorf("dropped = %+v", got)
	}
}

// A Client that reads the Events again from the first on still has the texts
// that only it knew: of a message that waits, of one that was dropped, and of
// one no Event named yet.
func TestRenewKeepsTheTextsNoEventCarries(t *testing.T) {
	q := newSeq()
	file := contract.Attachment{Label: "File #1", Path: "/tmp/a.txt"}
	events := []core.Event{
		core.MessageQueued{Header: q.stored(), MessageID: "m1", Source: core.MessageSourceFollowUp},
		core.MessageQueued{Header: q.stored(), MessageID: "m2", Source: core.MessageSourceFollowUp},
		core.MessageDropped{Header: q.stored(), MessageID: "m1", Source: core.MessageSourceFollowUp, Why: "run_ended"},
	}
	s := timeline.New()
	applyAll(s, events)
	s.NoteQueued("m1", contract.JoinAttachments("read [File #1]", []contract.Attachment{file}))
	s.NoteQueued("m2", "then Z")
	s.NoteQueued("m3", "and last")
	events = append(events, core.MessageQueued{Header: q.stored(), MessageID: "m3", Source: core.MessageSourceFollowUp})
	for range 2 {
		s = timeline.Renew(s)
		if len(s.Queue()) != 0 || len(s.Dropped()) != 0 {
			t.Fatalf("a renewed State holds queue %+v, dropped %+v", s.Queue(), s.Dropped())
		}
	}
	applyAll(s, events)
	if got := s.Dropped(); len(got) != 1 || got[0].Text != "read [File #1]" || len(got[0].Files) != 1 {
		t.Errorf("dropped = %+v", got)
	}
	if got := s.Queue(); len(got) != 2 || got[0].Text != "then Z" || got[1].Text != "and last" {
		t.Errorf("queue = %+v", got)
	}
}

func TestLedger(t *testing.T) {
	q := newSeq()
	calls := []models.ToolCall{
		call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "a.go"}),
		call(t, "c2", contract.ToolEdit, contract.EditArgs{Path: "a.go"}),
		call(t, "c3", contract.ToolWrite, contract.WriteArgs{Path: "b.go"}),
		call(t, "c4", contract.ToolEdit, contract.EditArgs{Path: "a.go"}),
		call(t, "c5", contract.ToolRead, contract.ReadArgs{Path: "a.go"}),
		call(t, "c6", contract.ToolBash, contract.BashArgs{Command: "npm run dev", Background: true}),
		call(t, "c7", contract.ToolLoadSkill, map[string]string{"name": "go"}),
		call(t, "c8", contract.ToolLoadSkill, map[string]string{"name": "go"}),
		call(t, "c9", contract.ToolEdit, contract.EditArgs{Path: "c.go"}),
		call(t, "c10", contract.ToolBash, contract.BashArgs{Command: "gofmt -w a.go; rm b.go; touch d.go"}),
		call(t, "c11", contract.ToolView, contract.ViewArgs{Path: "e.png"}),
	}
	events := []core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", calls...)}}
	meta := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	ok := models.ToolResultStatusOK
	events = append(events, toolRun(q, "c1", contract.ToolRead, ok, "", meta(contract.MetaPath, "/w/a.go"))...)
	events = append(events, toolRun(q, "c2", contract.ToolEdit, ok, "", meta(contract.MetaPath, "/w/a.go", contract.MetaAdded, "3", contract.MetaRemoved, "1"))...)
	events = append(events, toolRun(q, "c3", contract.ToolWrite, ok, "", meta(contract.MetaPath, "/w/b.go", contract.MetaAdded, "10", contract.MetaCreated, "true"))...)
	events = append(events, toolRun(q, "c4", contract.ToolEdit, ok, "", meta(contract.MetaPath, "/w/a.go", contract.MetaAdded, "2", contract.MetaRemoved, "2"))...)
	events = append(events, toolRun(q, "c5", contract.ToolRead, ok, "", meta(contract.MetaPath, "/w/a.go"))...)
	events = append(events, toolRun(q, "c6", contract.ToolBash, ok, "", meta(contract.MetaTaskID, "t1", contract.MetaPID, "42", contract.MetaLog, "/tmp/t1.log"))...)
	events = append(events, toolRun(q, "c7", contract.ToolLoadSkill, ok, "", meta(contract.MetaSkill, "go"))...)
	events = append(events, toolRun(q, "c8", contract.ToolLoadSkill, ok, "", meta(contract.MetaSkill, "go"))...)
	events = append(events, toolRun(q, "c9", contract.ToolEdit, models.ToolResultStatusFailed, "", meta(contract.MetaPath, "/w/c.go", contract.MetaAdded, "1"))...)
	changed := `[{"path":"/w/a.go"},{"path":"/w/b.go","deleted":true},{"path":"/w/d.go","created":true}]`
	events = append(events, toolRun(q, "c10", contract.ToolBash, ok, "", meta(contract.MetaExitCode, "0", contract.MetaChanged, changed))...)
	events = append(events, toolRun(q, "c11", contract.ToolView, ok, "", meta(contract.MetaPath, "/w/e.png"))...)
	l := fold(events).Ledger()

	want := []timeline.FileChange{
		{Path: "/w/a.go", Added: 5, Removed: 3},
		{Path: "/w/b.go", Added: 10, Created: true, Deleted: true},
		{Path: "/w/d.go", Created: true},
	}
	if !slices.Equal(l.Changed, want) {
		t.Fatalf("changed = %+v, want %+v", l.Changed, want)
	}
	if !slices.Equal(l.Read, []string{"/w/a.go", "/w/e.png"}) || !slices.Equal(l.Skills, []string{"go"}) {
		t.Fatalf("read = %v skills = %v", l.Read, l.Skills)
	}
	if len(l.Tasks) != 1 || l.Tasks[0] != (timeline.TaskRef{ID: "t1", PID: 42, Log: "/tmp/t1.log", Command: "npm run dev"}) {
		t.Fatalf("tasks = %+v", l.Tasks)
	}
}

// TestScratchpadFilesAreExcludedFromLedger checks file calls in both locations.
func TestScratchpadFilesAreExcludedFromLedger(t *testing.T) {
	q := newSeq()
	var events []core.Event
	for _, tool := range []string{contract.ToolWrite, contract.ToolEdit, contract.ToolRead} {
		for _, dir := range []string{"/scratch/", "/workspace/"} {
			path := dir + tool + ".txt"
			c := call(t, models.ToolCallID(path), tool, map[string]string{"path": path})
			meta := map[string]string{contract.MetaPath: path, contract.MetaAdded: "1"}
			if dir == "/scratch/" {
				meta[contract.MetaScratchpad] = "true"
			}
			events = append(events, core.ReplyEnded{Header: q.stored(), Message: replyMsg(models.MessageID(path), "", "", c)})
			events = append(events, toolRun(q, c.ID, tool, models.ToolResultStatusOK, "", meta)...)
		}
	}
	ledger := fold(events).Ledger()
	wantChanged := []timeline.FileChange{
		{Path: "/workspace/write.txt", Added: 1},
		{Path: "/workspace/edit.txt", Added: 1},
	}
	if !slices.Equal(ledger.Changed, wantChanged) {
		t.Errorf("changed = %+v, want %+v", ledger.Changed, wantChanged)
	}
	if want := []string{"/workspace/read.txt"}; !slices.Equal(ledger.Read, want) {
		t.Errorf("read = %v, want %v", ledger.Read, want)
	}
}

// The ledger names each MCP server whose tool a call that ended ok used, once,
// in order of first use.
func TestLedgerNamesTheMCPServersUsed(t *testing.T) {
	q := newSeq()
	ids := []string{"docs.search", contract.ToolRead, "web.get", "docs.fetch", "git.log"}
	calls := make([]models.ToolCall, len(ids)+1)
	for i, id := range ids {
		calls[i] = call(t, models.ToolCallID(fmt.Sprintf("c%d", i)), id, map[string]string{})
	}
	calls[len(ids)] = call(t, "c-proxy", contract.ToolCallTool, map[string]string{"tool": "ops.status"})
	events := []core.Event{core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "", calls...)}}
	for i, id := range ids {
		status := models.ToolResultStatusOK
		if id == "git.log" {
			status = models.ToolResultStatusFailed
		}
		events = append(events, toolRun(q, models.ToolCallID(fmt.Sprintf("c%d", i)), id, status, "", nil)...)
	}
	events = append(events, toolRun(q, "c-proxy", contract.ToolCallTool, models.ToolResultStatusOK, "ok", nil)...)
	if got := fold(events).Ledger().MCPServers; !slices.Equal(got, []string{"docs", "web", "ops"}) {
		t.Errorf("MCP servers = %v, want [docs web ops]", got)
	}
}

func TestContext(t *testing.T) {
	q := newSeq()
	built := func(hash string) core.ContextBuilt {
		return core.ContextBuilt{Header: q.stored(), PrefixHash: hash, Parts: []core.ContextPart{
			{Kind: core.ContextPartKindInstruction, Tokens: 1}, {Kind: core.ContextPartKindTools, Name: "read", Tokens: 2},
			{Kind: core.ContextPartKindSegment, Name: "1", Tokens: 3}, {Kind: core.ContextPartKindUser, Tokens: 3},
			{Kind: core.ContextPartKindReply, Tokens: 1}, {Kind: core.ContextPartKindToolResult, Name: "read", Tokens: 5}}}
	}
	created := core.SessionCreated{Header: q.stored(), Compactions: []core.Compaction{{}}}
	withNotices := built("h1")
	withNotices.Parts = append(withNotices.Parts,
		core.ContextPart{Kind: core.ContextPartKindNotice, Tokens: 6},
		core.ContextPart{Kind: core.ContextPartKindNotice, Tokens: 7},
	)
	s := fold([]core.Event{
		created,
		withNotices,
		core.TurnEnded{Header: q.stored(), Usage: models.Usage{InputTokens: 7}},
	})
	c := s.Context()
	if c.HistoryTokens != 4 {
		t.Errorf("history tokens = %d, want 4", c.HistoryTokens)
	}
	if c.NoticeTokens != 13 {
		t.Errorf("notice tokens = %d, want 13", c.NoticeTokens)
	}
	if c.TotalTokens != 28 || c.ToolResultsTokens != 5 || c.PrefixHash != "h1" || c.PrefixStable || c.Compactions != 1 || c.Usage.InputTokens != 7 {
		t.Fatalf("context = %+v", c)
	}
	s.Apply(built("h1"))
	if !s.Context().PrefixStable {
		t.Fatal("same hash not stable")
	}
	if c := s.Context(); c.NoticeTokens != 0 || c.TotalTokens != 15 || c.Usage.InputTokens != 7 {
		t.Fatalf("rebuilt context = %+v", c)
	}
	s.Apply(core.CompactionEnded{Header: q.stored()})
	s.Apply(built("h2"))
	if c := s.Context(); c.PrefixStable || c.Compactions != 2 {
		t.Fatalf("after compaction context = %+v", c)
	}
}

// The files a command counted and did not name are in the ledger once: a
// command run again counts the same files.
func TestLedgerCountsTheChangedFilesNotNamed(t *testing.T) {
	q := newSeq()
	var events []core.Event
	for _, id := range []models.ToolCallID{"c1", "c2"} {
		meta := map[string]string{contract.MetaChanged: `[{"path":"/w/a.go"}]`, contract.MetaChangedMore: "37"}
		events = append(events, core.ReplyEnded{Header: q.stored(), Message: replyMsg("m-"+models.MessageID(id), "", "", call(t, id, contract.ToolBash, contract.BashArgs{}))})
		events = append(events, toolRun(q, id, contract.ToolBash, models.ToolResultStatusOK, "", meta)...)
	}
	if l := fold(events).Ledger(); len(l.Changed) != 1 || l.ChangedMore != 37 {
		t.Errorf("the ledger names %d files and counts %d more, want 1 and 37", len(l.Changed), l.ChangedMore)
	}
}

// A compaction's item says the Recap the model wrote of what it closed, and
// not the lines that tell the model how to read the Segment back; with no
// Recap it says nothing.
func TestACompactionItemSaysItsRecap(t *testing.T) {
	for _, recap := range []string{"## What happened\nThe window was split.", ""} {
		q := newSeq()
		segment := core.Segment{Number: 1, Recap: "\n" + recap + "\n", Messages: []models.Message{
			models.UserMessage("<segment n=\"1\">\nread_segment(1) returns the segment in full.\n</segment>"),
			models.UserMessage("<recap n=\"1\">\n" + recap + "\n</recap>"),
		}}
		s := fold([]core.Event{
			core.SessionCreated{Header: q.stored()},
			core.SegmentClosed{Header: q.stored(), Segment: segment},
			core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{Segment: 1}},
		})
		var got []string
		for _, it := range s.Items() {
			if it.Kind == timeline.ItemCompaction {
				got = append(got, it.Text)
			}
		}
		if !slices.Equal(got, []string{recap}) {
			t.Errorf("the compaction's items say %q, want %q", got, recap)
		}
	}
}

// CompactionStarted closes an open streaming reply (such as a refused reply
// before overflow compaction) and stops live speed tracking.
func TestCompactionStartedClosesOpenReply(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	applyAll(s, []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "partial"},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyOverflow},
	})
	if got := s.Run().Activity; got != timeline.ActivityCompacting {
		t.Errorf("activity = %v, want compacting", got)
	}
	if s.LiveSpeed().Active {
		t.Errorf("live speed still active during compaction: %+v", s.LiveSpeed())
	}
	for _, it := range s.Items() {
		if it.Streaming {
			t.Errorf("item %+v still streaming after compaction_started", it)
		}
	}
}

// CompactionEnded records Elapsed on the compaction Item (preferring
// Compaction.ElapsedMS and falling back to timestamps for older Records) and
// on its recap row in the usage ledger.
func TestCompactionItemRecordsElapsed(t *testing.T) {
	q := newSeq()
	usage := models.Usage{InputTokens: 1000, OutputTokens: 50}
	s := fold([]core.Event{
		core.SessionCreated{Header: q.stored()},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyPastSoftCeiling},
		core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{Segment: 1, ElapsedMS: 12500, RecapElapsedMS: 12100, RecapUsage: &usage}},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyOnDemand},
		core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{Segment: 2}},
	})
	var items []*timeline.Item
	for _, it := range s.Items() {
		if it.Kind == timeline.ItemCompaction {
			items = append(items, it)
		}
	}
	if len(items) != 2 {
		t.Fatalf("compaction items = %d, want 2", len(items))
	}
	if items[0].Elapsed != 12500*time.Millisecond {
		t.Errorf("item 0 elapsed = %v, want 12.5s", items[0].Elapsed)
	}
	if items[1].Elapsed != tick {
		t.Errorf("item 1 fallback elapsed = %v, want %v", items[1].Elapsed, tick)
	}
	reqs := s.Requests()
	if len(reqs) != 1 || reqs[0].Elapsed != 12500*time.Millisecond || reqs[0].ReplyElapsed != 12100*time.Millisecond {
		t.Errorf("recap ledger row = %+v", reqs)
	}
}
