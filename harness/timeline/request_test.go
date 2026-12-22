package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// turnAt stamps h as the Turn n.
func turnAt(n models.TurnNumber, h core.Header) core.Header { h.Turn = n; return h }

// parts is a request of every kind of part, with tool results of two Tools.
var parts = []core.ContextPart{
	{Kind: core.ContextPartKindInstruction, Tokens: 300},
	{Kind: core.ContextPartKindTools, Name: "read", Tokens: 200},
	{Kind: core.ContextPartKindSegment, Name: "1", Tokens: 50},
	{Kind: core.ContextPartKindUser, Tokens: 40},
	{Kind: core.ContextPartKindToolCall, Name: "read", Tokens: 10},
	{Kind: core.ContextPartKindUser, Tokens: 25},
	{Kind: core.ContextPartKindToolResult, Name: "read", Tokens: 700},
	{Kind: core.ContextPartKindToolResult, Name: "bash", Tokens: 100},
}

// The parts of a request land on the row of their own Turn, as the last
// request the Turn built: the one after a compaction in it, which gave the
// Turn its row after the request of the compaction, and after a refusal as too
// long. A retried call changes nothing but the start time.
func TestRequestPartsLandOnTheirTurn(t *testing.T) {
	q := newSeq()
	refused := []core.ContextPart{{Kind: core.ContextPartKindInstruction, Tokens: 999}}
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: turnAt(1, q.stored())},
		core.CompactionEnded{Header: q.stored(), Running: "run-1", Compaction: &core.Compaction{RecapUsage: &recapUsage}},
		core.ContextBuilt{Header: turnAt(1, q.stored()), Parts: refused},
		core.ReplyStarted{Header: turnAt(1, q.stored()), MessageID: "a1"},
		core.CompactionEnded{Header: q.stored(), Running: "run-1", Compaction: &core.Compaction{RecapUsage: &recapUsage}},
		core.ContextBuilt{Header: turnAt(1, q.stored()), Parts: parts},
		core.ReplyStarted{Header: turnAt(1, q.stored()), MessageID: "a2"},
		core.ModelRetried{Header: turnAt(1, q.stored()), Attempt: 1},
		core.ReplyStarted{Header: turnAt(1, q.stored()), MessageID: "a3"},
		core.ReplyEnded{Header: turnAt(1, q.stored()), Model: "model-a", Message: replyMsg("a3", "Hi", "")},
		core.TurnEnded{Header: turnAt(1, q.stored()), Usage: firstUsage},
		core.TurnStarted{Header: turnAt(2, q.stored())},
		core.ContextBuilt{Header: turnAt(2, q.stored())},
		core.ReplyStarted{Header: turnAt(2, q.stored()), MessageID: "b1"},
		core.ReplyEnded{Header: turnAt(2, q.stored()), Model: "model-a", Message: replyMsg("b1", "Hi", "")},
		core.TurnEnded{Header: turnAt(2, q.stored()), Usage: secondUsage},
	}
	rows := fold(events).Requests()
	if len(rows) != 4 {
		t.Fatalf("requests = %+v, want 2 compactions and 2 Turns", rows)
	}
	want := &timeline.RequestTokens{Total: 1425, Setup: 500, User: 65, Results: []timeline.ToolTokens{{Tool: "read", Tokens: 700}, {Tool: "bash", Tokens: 100}}}
	got := rows[2].Request
	if got == nil || got.Total != want.Total || got.Setup != want.Setup || got.User != want.User || !slices.Equal(got.Results, want.Results) {
		t.Errorf("turn 1 request = %+v, want %+v", got, want)
	}
	if rows[0].Request != nil || rows[1].Request != nil {
		t.Errorf("a compaction's request holds parts: %+v %+v", rows[0], rows[1])
	}
	if rows[3].Request != nil {
		t.Errorf("a Turn with no parts (a Record written before them) holds %+v", rows[3].Request)
	}
	if !rows[2].StartedAt.Equal(at(10)) {
		t.Errorf("turn 1 started its call at %v, want the last start, %v", rows[2].StartedAt, at(10))
	}
}

// A compaction no model wrote leaves no row, so the next Turn says it
// followed one: whether it ended between two Runs or inside the Turn.
func TestAModellessCompactionMarksTheNextTurn(t *testing.T) {
	q := newSeq()
	bare := func() core.Event {
		return core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{}}
	}
	turn := func(n models.TurnNumber, midway bool) []core.Event {
		events := []core.Event{core.TurnStarted{Header: turnAt(n, q.stored())}}
		if midway {
			events = append(events, bare())
		}
		return append(events, core.TurnEnded{Header: turnAt(n, q.stored()), Usage: firstUsage})
	}
	events := slices.Concat(turn(1, false), []core.Event{bare()}, turn(2, false), turn(3, true), turn(4, false))
	rows := fold(events).Requests()
	var got []bool
	for _, r := range rows {
		got = append(got, r.Compacted)
	}
	if want := []bool{false, true, true, false}; !slices.Equal(got, want) {
		t.Errorf("compacted = %v over %d rows, want %v", got, len(rows), want)
	}
}

// Compacted says a compaction ended since the last Turn started, until the
// next Turn starts.
func TestStateSaysAFreshCompaction(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	step := func(e core.Event, want bool) {
		t.Helper()
		s.Apply(e)
		if got := s.Compacted(); got != want {
			t.Errorf("after %T: compacted = %v, want %v", e, got, want)
		}
	}
	step(core.TurnStarted{Header: turnAt(1, q.stored())}, false)
	step(core.TurnEnded{Header: turnAt(1, q.stored()), Usage: firstUsage}, false)
	step(core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{}}, true)
	step(core.TurnStarted{Header: turnAt(2, q.stored())}, false)
	step(core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{}}, false)
}
