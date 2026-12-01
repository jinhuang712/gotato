package timeline_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/gotato"
)

// tick is the time between two Events a seq stamps.
const tick = time.Second

// seq stamps Headers for hand-built Events: each stored header takes the next
// Number, a delta header repeats the Number of the stored Event before it, and
// every header is one tick after the one before.
type seq struct {
	number uint64
	at     time.Time
	run    core.RunID
}

func newSeq() *seq {
	return &seq{at: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), run: "run-1"}
}

func (q *seq) stored() gotato.Header {
	q.number++
	q.at = q.at.Add(tick)
	return gotato.Header{Time: q.at, SessionID: "s1", Number: q.number, RunID: q.run}
}

func (q *seq) delta() gotato.Header {
	q.at = q.at.Add(tick)
	return gotato.Header{Time: q.at, SessionID: "s1", Number: q.number, RunID: q.run}
}

func applyAll(s *timeline.State, events []gotato.Event) {
	for _, e := range events {
		s.Apply(e)
	}
}

func fold(events []gotato.Event) *timeline.State {
	s := timeline.New()
	applyAll(s, events)
	return s
}

func userMsg(id core.MessageID, text string) core.Message {
	m := core.UserMessage(text)
	m.ID = id
	return m
}

func replyMsg(id core.MessageID, text, reasoning string, calls ...core.ToolCall) core.Message {
	m := core.Message{ID: id, Role: core.RoleAssistant, ToolCalls: calls}
	if reasoning != "" {
		m.Parts = append(m.Parts, core.ContentPart{Kind: core.ContentKindReasoning, Text: reasoning})
	}
	if text != "" {
		m.Parts = append(m.Parts, core.ContentPart{Kind: core.ContentKindText, Text: text})
	}
	return m
}

func call(t *testing.T, id core.ToolCallID, tool string, args any) core.ToolCall {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return core.ToolCall{ID: id, ToolID: tool, Arguments: raw}
}

func resultMsg(id core.MessageID, callID core.ToolCallID, status core.ToolResultStatus, text string, meta map[string]string) core.Message {
	return core.Message{ID: id, Role: core.RoleToolResult, ToolResult: &core.ToolResult{
		CallID: callID, Status: status, Metadata: meta, Executed: true,
		Content: []core.ContentPart{{Kind: core.ContentKindText, Text: text}},
	}}
}

// toolRun returns the stored Events of one finished tool call.
func toolRun(q *seq, callID core.ToolCallID, tool string, status core.ToolResultStatus, text string, meta map[string]string) []gotato.Event {
	return []gotato.Event{
		gotato.ToolStarted{Header: q.stored(), CallID: callID, ToolID: tool},
		gotato.ToolEnded{Header: q.stored(), CallID: callID, ToolID: tool, Status: status, Executed: true, ElapsedMS: 250},
		gotato.ToolResultCommitted{Header: q.stored(), CallID: callID, Status: status,
			Message: resultMsg(core.MessageID("res-"+string(callID)), callID, status, text, meta)},
	}
}

func kinds(items []*timeline.Item) []timeline.ItemKind {
	out := make([]timeline.ItemKind, len(items))
	for i, it := range items {
		out[i] = it.Kind
	}
	return out
}

func ids(items []*timeline.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func wantKinds(t *testing.T, s *timeline.State, want ...timeline.ItemKind) {
	t.Helper()
	got := kinds(s.Items())
	if len(got) != len(want) {
		t.Fatalf("item kinds = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("item kinds = %v, want %v", got, want)
		}
	}
}
