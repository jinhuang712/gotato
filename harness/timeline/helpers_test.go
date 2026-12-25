package timeline_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// tick is the time between two Events a seq stamps.
const tick = time.Second

// seq stamps Headers for hand-built Events: each stored header takes the next
// Number, a delta header repeats the Number of the stored Event before it, and
// every header is one tick after the one before.
type seq struct {
	number uint64
	at     time.Time
	run    models.RunID
}

func newSeq() *seq {
	return &seq{at: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), run: "run-1"}
}

func (q *seq) stored() core.Header {
	q.number++
	q.at = q.at.Add(tick)
	return core.Header{Time: q.at, SessionID: "s1", Number: q.number, RunID: q.run}
}

func (q *seq) delta() core.Header {
	q.at = q.at.Add(tick)
	return core.Header{Time: q.at, SessionID: "s1", Number: q.number, RunID: q.run}
}

func applyAll(s *timeline.State, events []core.Event) {
	for _, e := range events {
		s.Apply(e)
	}
}

func fold(events []core.Event) *timeline.State {
	s := timeline.New()
	applyAll(s, events)
	return s
}

func userMsg(id models.MessageID, text string) models.Message {
	return messageOf(id, wording.Said{Words: text})
}

// messageOf is a message as the Harness commits it.
func messageOf(id models.MessageID, said wording.Said) models.Message {
	text, metadata := said.Written("", "")
	m := models.UserMessage(text)
	m.ID, m.Parts[0].Metadata = id, metadata
	return m
}

func replyMsg(id models.MessageID, text, reasoning string, calls ...models.ToolCall) models.Message {
	m := models.Message{ID: id, Role: models.RoleAssistant, ToolCalls: calls}
	if reasoning != "" {
		m.Parts = append(m.Parts, models.ContentPart{Kind: models.ContentKindReasoning, Text: reasoning})
	}
	if text != "" {
		m.Parts = append(m.Parts, models.ContentPart{Kind: models.ContentKindText, Text: text})
	}
	return m
}

func call(t *testing.T, id models.ToolCallID, tool string, args any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return models.ToolCall{ID: id, ToolID: tool, Arguments: raw}
}

func resultMsg(id models.MessageID, callID models.ToolCallID, status models.ToolResultStatus, text string, meta map[string]string) models.Message {
	return models.Message{
		ID: id, Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		ToolResult: &models.ToolResult{CallID: callID, Status: status, Metadata: meta, Executed: true},
	}
}

// toolRun returns the stored Events of one finished tool call.
func (q *seq) toolRun(callID models.ToolCallID, tool string, status models.ToolResultStatus, text string, meta map[string]string) []core.Event {
	return []core.Event{
		core.ToolStarted{Header: q.stored(), CallID: callID, ToolID: tool},
		core.ToolEnded{Header: q.stored(), CallID: callID, ToolID: tool, Status: status, Executed: true, ElapsedMS: 250},
		core.ToolResultCommitted{Header: q.stored(), CallID: callID, Status: status,
			Message: resultMsg(models.MessageID("res-"+string(callID)), callID, status, text, meta)},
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
