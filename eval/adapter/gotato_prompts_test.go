package adapter

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// promptsFixture is what gotato-run printed in one real trial of the task
// ledger-in-steps, 8 prompts in one Session, with its paths rewritten.
const promptsFixture = "testdata/ledger-in-steps.events.jsonl"

// The Events of several Runs become one trace: each request knows the
// prompt it answers, in order and with none skipped, and the bytes of the
// Tool Results that entered before it, which add up to the calls' results.
func TestARunOfSeveralPromptsBecomesOneTrace(t *testing.T) {
	tr, err := parseGotatoFile(promptsFixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Requests) != 35 || len(tr.Calls) != 55 || tr.Final.Status != trace.StatusCompleted {
		t.Fatalf("%d requests, %d calls, final %q", len(tr.Requests), len(tr.Calls), tr.Final.Status)
	}
	prompt, entered := 0, 0
	for i, r := range tr.Requests {
		if r.Prompt != prompt && r.Prompt != prompt+1 {
			t.Errorf("request %d answers prompt %d after prompt %d", i+1, r.Prompt, prompt)
		}
		prompt = r.Prompt
		if r.ToolResultBytes == nil {
			t.Fatalf("request %d has no Tool Result bytes", i+1)
		}
		entered += *r.ToolResultBytes
		if r.Prompt != tr.Requests[max(i-1, 0)].Prompt && *r.ToolResultBytes != 0 {
			t.Errorf("request %d opens prompt %d with %d bytes of Tool Results", i+1, r.Prompt, *r.ToolResultBytes)
		}
	}
	if tr.Requests[0].Prompt != 1 || prompt != 8 {
		t.Errorf("prompts run from %d to %d, want 1 to 8", tr.Requests[0].Prompt, prompt)
	}
	results := 0
	for _, c := range tr.Calls {
		results += *c.ResultBytes
	}
	if entered != results || entered == 0 {
		t.Errorf("Tool Result bytes before requests = %d, results = %d", entered, results)
	}
	if len(tr.Marks) != 0 {
		t.Errorf("marks = %v, want none: the trial neither compacted nor spilled", tr.Marks)
	}
}

func TestCallsUseRequestPositionsAcrossPrompts(t *testing.T) {
	reply := func(run models.RunID, message models.MessageID, ids ...models.ToolCallID) core.ReplyEnded {
		m := models.Message{ID: message, Role: models.RoleAssistant}
		for _, id := range ids {
			m.ToolCalls = append(m.ToolCalls, models.ToolCall{ID: id, ToolID: "read"})
		}
		return core.ReplyEnded{RunID: run, Turn: 1, Message: m}
	}
	tr := parseGotato([]core.Event{
		core.RunStarted{RunID: "r1"},
		reply("r1", "m1", "c1", "c2"),
		replyOf("r1", "m2", 100),
		core.RunStarted{RunID: "r2"},
		reply("r2", "m3", "c3"),
	})
	want := []int{1, 1, 3}
	if len(tr.Calls) != len(want) {
		t.Fatalf("got %d calls, want %d", len(tr.Calls), len(want))
	}
	for i, call := range tr.Calls {
		if call.Request != want[i] || call.Turn != 1 {
			t.Errorf("call %s = request %d, Turn %d. Want request %d, Turn 1", call.ID, call.Request, call.Turn, want[i])
		}
	}
}

// replyOf is a ReplyEnded of run with input tokens.
func replyOf(run models.RunID, id string, input uint64) core.Event {
	at := time.Unix(0, 0)
	m := models.Message{ID: models.MessageID(id), Role: models.RoleAssistant, Usage: models.Usage{InputTokens: input}}
	return core.ReplyEnded{RunID: run, Time: at, Message: m}
}

// A compaction and a Tool Result over one page are marks tied to the
// request they came before; one after the last request points past it.
func TestMarksAreTiedToTheNextRequest(t *testing.T) {
	events := []core.Event{
		core.RunStarted{RunID: "r1"},
		replyOf("r1", "m1", 100),
		core.ToolResultSpilled{CallID: "c1", ToolID: "bash", Bytes: 50000},
		replyOf("r1", "m2", 900),
		core.RunStarted{RunID: "r2"},
		core.CompactionEnded{Why: core.CompactionWhyPastCeiling},
		replyOf("r2", "m3", 300),
		core.CompactionEnded{Why: core.CompactionWhyBeforeCacheExpires},
	}
	tr := parseGotato(events)
	want := []trace.Mark{
		{Kind: trace.MarkLargeResult, Before: 1, Tool: "bash", Bytes: 50000},
		{Kind: trace.MarkCompaction, Before: 2, Why: string(core.CompactionWhyPastCeiling)},
		{Kind: trace.MarkCompaction, Before: 3, Why: string(core.CompactionWhyBeforeCacheExpires)},
	}
	if len(tr.Marks) != len(want) {
		t.Fatalf("marks = %+v, want %+v", tr.Marks, want)
	}
	for i := range want {
		if tr.Marks[i] != want[i] {
			t.Errorf("mark %d = %+v, want %+v", i, tr.Marks[i], want[i])
		}
	}
	if p := []int{tr.Requests[0].Prompt, tr.Requests[1].Prompt, tr.Requests[2].Prompt}; p[0] != 1 || p[1] != 1 || p[2] != 2 {
		t.Errorf("prompts = %v, want 1 1 2", p)
	}
}
